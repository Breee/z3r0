package zero

import (
	"net/http"
	"slices"

	"github.com/Breee/z3r0/internal/policy"
)

// FirstRun is the first run of a workspace that has no policy yet (schema
// FirstRun). The server computes the plan; the client renders it and sends
// its choice back. Needed is false when there is nothing to ask.
type FirstRun struct {
	Needed  bool          `json:"needed"`
	Presets []FirstPreset `json:"presets"`
	Caps    []FirstCap    `json:"caps"`
	Titles  FirstTitles   `json:"titles"`
	Policy  []string      `json:"policy"` // the proposed policy, as the lines of the approval
}

// FirstPreset is a package source found in the workspace (a tick box).
type FirstPreset struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Hosts   []string `json:"hosts"`
	Default bool     `json:"default"`
}

// FirstCap is a permission the user may tick (a tick box).
type FirstCap struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Default bool   `json:"default"`
}

// FirstTitles are the texts the first-run screen shows around the boxes.
type FirstTitles struct {
	HostsTitle string `json:"hostsTitle"`
	HostsText  string `json:"hostsText"`
	CapsTitle  string `json:"capsTitle"`
	CapsText   string `json:"capsText"`
}

// FirstChoice is the body of POST /v1/workspaces/{id}/first-run/preview: the
// names of the package sources (presets) and the permissions the user ticked.
type FirstChoice struct {
	Presets      []string `json:"presets"`
	Capabilities []string `json:"capabilities"`
}

// FirstPreview answers the preview: the policy that would be written for the
// choice, as the lines the approval shows.
type FirstPreview struct {
	Policy []string `json:"policy"`
}

// firstRunOf is the first-run plan of a sandbox: the presets found in its
// repositories, the permissions to tick, and the proposal for the defaults.
func firstRunOf(s *Sandbox) FirstRun {
	needed, found, names := policy.FirstRunPlan(s.repos(), s.workspacePolicy())
	if !needed {
		return FirstRun{Needed: false, Presets: []FirstPreset{}, Caps: []FirstCap{}}
	}
	out := FirstRun{Needed: true, Presets: []FirstPreset{}, Caps: []FirstCap{},
		Titles: FirstTitles{policy.HostsTitle, policy.HostsText, policy.CapsTitle, policy.CapsText}}
	for _, p := range policy.Presets {
		for _, n := range names {
			if n == p.Name {
				out.Presets = append(out.Presets, FirstPreset{Name: p.Name, Label: policy.PresetLabel(p), Hosts: p.Hosts, Default: true})
			}
		}
	}
	for _, c := range policy.DefaultCaps {
		out.Caps = append(out.Caps, FirstCap{Key: c, Label: policy.CapLabel(c), Default: true})
	}
	for _, c := range policy.OptionalCaps {
		out.Caps = append(out.Caps, FirstCap{Key: c, Label: policy.CapLabel(c), Default: false})
	}
	out.Policy = policyLines(policy.FirstRunPolicy(found, names, policy.DefaultCaps))
	return out
}

// allChoosableCaps are the permissions a first run can ask for.
func allChoosableCaps() []string {
	return append(slices.Clone(policy.DefaultCaps), policy.OptionalCaps...)
}

// policyLines is a policy as the lines an approval shows.
func policyLines(p *policy.Policy) []string {
	return splitLines(string(policy.Render(p)))
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// serveFirstRun answers GET /v1/workspaces/{id}/first-run.
func serveFirstRun(w http.ResponseWriter, _ *http.Request, p []string) {
	ws, ok := apiWorkspace(w, p[1])
	if !ok {
		return
	}
	s, err := apiSandbox(ws.Name)
	if err != nil {
		apiError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, firstRunOf(s))
}

// servePreview answers POST /v1/workspaces/{id}/first-run/preview: the policy
// the choice would write. A choice the policy does not allow is a 400.
func servePreview(w http.ResponseWriter, r *http.Request, p []string) {
	ws, ok := apiWorkspace(w, p[1])
	if !ok {
		return
	}
	var c FirstChoice
	if err := decodeBody(w, r, &c); err != nil {
		return
	}
	if err := policy.CheckChosenCaps(c.Capabilities); err != nil {
		apiError(w, http.StatusBadRequest, codeBadRequest, err.Error())
		return
	}
	// FirstRunPolicy drops a name it does not know without a word; a choice
	// that names one is refused instead, so nothing the user ticked vanishes.
	for _, cap := range c.Capabilities {
		if !slices.Contains(allChoosableCaps(), cap) {
			apiError(w, http.StatusBadRequest, codeBadRequest, "unknown permission "+cap)
			return
		}
	}
	for _, name := range c.Presets {
		if !slices.ContainsFunc(policy.Presets, func(p policy.Preset) bool { return p.Name == name }) {
			apiError(w, http.StatusBadRequest, codeBadRequest, "unknown package source "+name)
			return
		}
	}
	s, err := apiSandbox(ws.Name)
	if err != nil {
		apiError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	_, found, _ := policy.FirstRunPlan(s.repos(), s.workspacePolicy())
	shown := policy.FirstRunPolicy(found, c.Presets, c.Capabilities)
	writeJSON(w, http.StatusOK, FirstPreview{Policy: policyLines(shown)})
}
