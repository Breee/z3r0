package zero

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/doctor"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/workspace"
)

// The four states of a part in the top block: a problem is red, off and
// unknown are grey, and everything else is green.
const (
	partOK      = "ok"
	partBad     = "bad"
	partOff     = "off"
	partUnknown = "unknown"
)

// partState is one line of the top block. Value is the short word shown in
// the header; Note is the full explanation in the help view.
type partState struct {
	Name, State, Value, Note string
	Reason                   string // why it is not ok, shown after the value
}

// partProbes are the checks behind a part line. Tests replace the fields;
// defaultPartProbes talks to the real services.
type partProbes struct {
	runtimes   func() []string
	reachable  func(string) bool
	helper     func() bool
	aiModels   func() bool
	config     func() *workspace.Config
	gitLab     func(*workspace.Config) (bool, string)
	modelLogin func() string
	identity   func() (on bool, problem string)
}

// defaultPartProbes is what a bare `zero` uses.
func defaultPartProbes() partProbes {
	return partProbes{
		runtimes:   installedRuntimes,
		reachable:  gatewayReachable,
		helper:     gateUp,
		aiModels:   externalLiteLLMUp,
		config:     func() *workspace.Config { c, _ := loadConfig(); return c },
		gitLab:     partGitLab,
		modelLogin: modelLogin,
		identity: func() (bool, string) {
			if !identityOn() {
				return false, ""
			}
			return true, identityProblem()
		},
	}
}

// gatewayProbeTimeout bounds the sandbox service probe: it runs in the
// background and must not hold a screen reload (ADR 0065).
const gatewayProbeTimeout = 3 * time.Second

// gatewayReachable asks the sandbox service of one gateway by name (#205).
func gatewayReachable(gw string) bool {
	return openshell.For(gw).ReachableWithin(gatewayProbeTimeout)
}

// partNames are the words of the spec for the container tools.
var partNames = map[string]string{
	"podman":          "Podman",
	"docker-rootless": "Docker",
	"docker":          "System Docker",
}

// partGitLab checks the sign-in of every GitLab a configured workspace uses,
// as recorded in its directories' origin remotes. With no GitLab project it
// asks nothing and reports a neutral value.
func partGitLab(c *workspace.Config) (bool, string) {
	hosts := map[string]bool{}
	if c != nil {
		for _, w := range c.Workspaces {
			if w == nil {
				continue
			}
			for _, dir := range w.Directories {
				origin, _ := core.Sh("git", "-C", dir, "remote", "get-url", "origin")
				if host, _, ok := gitlab.ParseRemote(strings.TrimSpace(origin)); ok && !slices.Contains(doctor.NotGitlab, host) {
					hosts[host] = true
				}
			}
		}
	}
	for host := range hosts {
		g := gitlab.Forge{HostName: host}
		if why := g.LoginProblem(); why != "" {
			return true, why + "; fix: zero auth login --hostname " + host
		}
	}
	return len(hosts) > 0, ""
}

// modelsEnabled reports whether a workspace takes its models through zero's
// AI model service. The same condition decides `zero doctor`'s model sign-in.
func modelsEnabled(c *workspace.Config) bool {
	if c == nil || c.LiteLLM == "" {
		return false
	}
	for _, w := range c.Workspaces {
		if usesModelProxy(w) {
			return true
		}
	}
	return false
}

// usesModelProxy reports whether a workspace takes its models through zero's
// AI model service: it names models, or it does not set them (the default).
// Both modelsEnabled and hostLoginNeeded decide from this one rule.
func usesModelProxy(w *workspace.Workspace) bool {
	return w != nil && (len(w.Models) > 0 || !w.ModelsSet)
}

// cheapParts are the checks of every overview load: sandbox service per
// container tool, zero's helper and the AI model service. Where the overview
// already asked a gateway, its answer is used instead of a second call.
func cheapParts(o *overview, p partProbes) []partState {
	var out []partState
	var rts []string
	if p.runtimes != nil {
		rts = p.runtimes()
	}
	for _, rt := range rts {
		name := partNames[rt]
		if name == "" {
			name = rt
		}
		gw := openshell.Gateways[rt]
		up := false
		switch {
		case o != nil && o.reachable != nil:
			up = o.reachable[gw]
		case p.reachable != nil:
			up = p.reachable(gw)
		}
		st := partState{Name: name, State: partBad, Value: "not answering",
			Note: "sandbox service for " + name + " does not answer; fix: sudo zero install"}
		if up {
			st.State, st.Value, st.Note = partOK, "ready", "sandbox service for "+name+" is answering"
		}
		out = append(out, st)
	}
	helper := partState{Name: "Helper", State: partUnknown, Value: "…", Note: "not checked"}
	if p.helper != nil {
		helper.State, helper.Value, helper.Note = partBad, "not running", "zero's helper is not running; fix: zero up"
		if p.helper() {
			helper.State, helper.Value, helper.Note = partOK, "running", "zero's helper is running"
		}
	}
	out = append(out, helper)

	cfg := (*workspace.Config)(nil)
	if p.config != nil {
		cfg = p.config()
	}
	ai := partState{Name: "AI models", State: partOff, Value: "off", Note: "no workspace uses the AI model service"}
	if modelsEnabled(cfg) {
		ai.State, ai.Value, ai.Note = partUnknown, "…", "not checked"
		if p.aiModels != nil {
			ai.State, ai.Value, ai.Note = partBad, "not answering", "the external LiteLLM does not answer; check: zero auth status litellm, and that litellm is the right URL"
			if p.aiModels() {
				ai.State, ai.Value, ai.Note = partOK, "ready", "the external LiteLLM is answering"
			}
		}
	}
	out = append(out, ai)
	return out
}

// slowParts are the sign-in checks. They run in their own command, away from
// the five-second reload.
func slowParts(c *workspace.Config, p partProbes) []partState {
	gl := partState{Name: "GitLab", State: partOff, Value: "no GitLab project", Note: "no GitLab project in the workspaces"}
	if p.gitLab != nil {
		needed, problem := p.gitLab(c)
		switch {
		case !needed:
		case problem == "":
			gl.State, gl.Value, gl.Note = partOK, "signed in", "GitLab sign-in works"
		default:
			gl.State, gl.Value, gl.Note = partBad, "not signed in", problem
			gl.Reason, _, _ = strings.Cut(problem, "; fix:")
		}
	}
	ms := partState{Name: "Model sign-in", State: partOff, Value: "not needed", Note: "every workspace uses the AI model service"}
	if hostLoginNeeded(c) {
		ms.State, ms.Value, ms.Note = partBad, "missing", "no model sign-in; fix: opencode auth login"
		if p.modelLogin != nil {
			if problem := p.modelLogin(); problem == "" {
				ms.State, ms.Value, ms.Note = partOK, "ok", "model sign-in works"
			} else {
				ms.Note = problem
			}
		}
	}
	return []partState{gl, ms, identityPart(p)}
}

// identityPart is on, off, or what is wrong with the identity part.
func identityPart(p partProbes) partState {
	id := partState{Name: "Identity", State: partOff, Value: "off", Note: "the identity part is off; turn it on: sudo zero install --identity"}
	if p.identity == nil {
		return id
	}
	on, problem := p.identity()
	switch {
	case !on:
	case problem == "":
		id.State, id.Value, id.Note = partOK, "on", "the identity part works"
	default:
		id.State, id.Value, id.Note = partBad, "problem", problem
		id.Reason, _, _ = strings.Cut(problem, "; run:")
	}
	return id
}

// unknownSignIns are the lines shown until the background check answers.
func unknownSignIns() []partState {
	return []partState{
		{Name: "GitLab", State: partUnknown, Value: "…", Note: "checking in the background"},
		{Name: "Model sign-in", State: partUnknown, Value: "…", Note: "checking in the background"},
		{Name: "Identity", State: partUnknown, Value: "…", Note: "checking in the background"},
	}
}

// externalLiteLLMUp is the AI model service's health: the external LiteLLM
// (config litellm, ADR 0105) answers its liveliness route. Nothing is started
// on this machine; a failure is the endpoint's, shown as "not answering".
func externalLiteLLMUp() bool {
	c, err := loadConfig()
	if err != nil || c == nil || c.LiteLLM == "" {
		return false
	}
	cl := http.Client{Timeout: 2 * time.Second}
	resp, err := cl.Get(strings.TrimRight(c.LiteLLM, "/") + "/health/liveliness")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}
