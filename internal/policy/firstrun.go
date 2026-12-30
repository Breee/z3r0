package policy

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"
)

// Preset is a set of hosts a kind of project needs, found by a file in it.
type Preset struct {
	Name  string
	Files []string
	Hosts []string
}

var Presets = []Preset{
	{"Go modules", []string{"go.mod"}, []string{"proxy.golang.org", "sum.golang.org"}},
	{"npm", []string{"package.json"}, []string{"registry.npmjs.org"}},
	{"Python", []string{"requirements.txt", "pyproject.toml"}, []string{"pypi.org", "files.pythonhosted.org"}},
	{"Rust", []string{"Cargo.toml"}, []string{"crates.io", "index.crates.io", "static.crates.io"}},
}

// CapText says in plain words what each permission lets the agent do. The
// first-run questions, the workspace screen and the guide use these texts.
var CapText = map[string]string{
	"git.read":             "read the repositories of this workspace",
	"git.commit":           "commit inside the sandbox",
	"git.push":             "push, only to its own branch zero/...",
	"gitlab.issue.read":    "read issues",
	"gitlab.mr.read":       "read merge requests and their comments",
	"gitlab.pipeline.read": "read pipelines and job logs",
	core.CapCIRun:          "pipelines run on the agent's pushes (off: skipped, you start them)",
	core.CapMRCreate:       "a push may open a merge request of this workspace (with ci.run off, its title gets [skip ci])",
}

const (
	HostsTitle = "Hosts the sandbox may reach"
	HostsText  = "Package sources found in this workspace. GitLab and the AI model service are always reachable; every other host is refused."
	CapsTitle  = "What the agent may do"
	CapsText   = "Ticked is the safe default: read, commit and push only to its own branch. Enter keeps it."
)

// OptionalCaps are off by default.
var OptionalCaps = []string{core.CapCIRun, core.CapMRCreate}

func CapLabel(c string) string { return c + ": " + CapText[c] }

func PresetLabel(p Preset) string { return p.Name + ": " + strings.Join(p.Hosts, ", ") }

func DetectPresets(dir string) []Preset {
	var found []Preset
	for _, p := range Presets {
		if slices.ContainsFunc(p.Files, func(f string) bool { return core.FileExists(filepath.Join(dir, f)) }) {
			found = append(found, p)
		}
	}
	return found
}

// CheckSentFirstRun refuses a first-run policy that the server did not offer:
// every capability must be a known permission, and every host must be a host
// of a package source (Presets). The server writes only what it offered; a
// request from a client that is not the screen can name nothing else (#473).
func CheckSentFirstRun(caps, hosts []string) error {
	known := map[string]bool{}
	for _, c := range append(append([]string{}, DefaultCaps...), OptionalCaps...) {
		known[c] = true
	}
	for _, c := range caps {
		if !known[c] {
			return fmt.Errorf("unknown permission %q; the first run offers only the permissions zero knows", c)
		}
	}
	offered := map[string]bool{}
	for _, p := range Presets {
		for _, h := range p.Hosts {
			offered[h] = true
		}
	}
	for _, h := range hosts {
		if !offered[h] {
			return fmt.Errorf("host %q is not a package source of the first run; refused", h)
		}
	}
	return nil
}

func CheckChosenCaps(caps []string) error {
	if len(caps) == 0 {
		return errors.New("choose at least one permission")
	}
	return nil
}

// FirstRunPlan reports whether the workspace still needs its policy (its
// policy block is empty) and the presets found in its directories.
func FirstRunPlan(repos []string, wsPolicy Policy) (needed bool, found map[string][]Preset, names []string) {
	found = map[string][]Preset{}
	for _, top := range repos {
		found[top] = DetectPresets(top)
	}
	for _, p := range Presets {
		for _, top := range repos {
			if slices.ContainsFunc(found[top], func(f Preset) bool { return f.Name == p.Name }) {
				names = append(names, p.Name)
				break
			}
		}
	}
	needed = len(wsPolicy.Capabilities) == 0 && len(wsPolicy.Network.Allow) == 0
	return needed, found, names
}

// FirstRunPolicy builds the workspace policy from the chosen presets that
// were found in its directories, and the chosen permissions in their usual
// order.
func FirstRunPolicy(found map[string][]Preset, chosen, caps []string) *Policy {
	p := &Policy{}
	seen := map[string]bool{}
	for _, presets := range found {
		for _, pr := range presets {
			if !slices.Contains(chosen, pr.Name) {
				continue
			}
			for _, h := range pr.Hosts {
				if !seen[h] {
					seen[h] = true
					p.Network.Allow = append(p.Network.Allow, h)
				}
			}
		}
	}
	for _, c := range append(slices.Clone(DefaultCaps), core.CapCIRun, core.CapMRCreate) {
		if slices.Contains(caps, c) {
			p.Capabilities = append(p.Capabilities, c)
		}
	}
	return p
}

// WriteFirstRun saves the chosen permissions into the workspace's policy
// block (ADR 0082). Save keeps the comments of the config file.
func WriteFirstRun(workspaceName string, p *Policy) error {
	cfg, err := workspace.Load()
	if err != nil {
		return fmt.Errorf("first run: %w; nothing written", err)
	}
	ws, ok := cfg.Workspaces[workspaceName]
	if !ok {
		return fmt.Errorf("first run: workspace %q not found; nothing written", workspaceName)
	}
	ws.Policy.Capabilities = slices.Clone(p.Capabilities)
	ws.Policy.Network.Allow = slices.Clone(p.Network.Allow)
	cfg.Workspaces[workspaceName] = ws
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("first run: %w; nothing written", err)
	}
	return nil
}

// Render shows a policy as the policy: block of a workspace (ADR 0082).
func Render(p *Policy) []byte {
	var b strings.Builder
	b.WriteString("  policy:\n")
	if len(p.Network.Allow) > 0 {
		b.WriteString("    network:\n      allow:\n")
		for _, h := range p.Network.Allow {
			b.WriteString("        - " + h + "\n")
		}
	}
	b.WriteString("    capabilities:\n")
	for _, c := range p.Capabilities {
		b.WriteString("      - " + c + "\n")
	}
	return []byte(b.String())
}
