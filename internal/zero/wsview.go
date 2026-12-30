package zero

import (
	"path/filepath"
	"strings"
)

// wsView is what the screen shows of a workspace's config: its directories,
// model, tools and the policy the server reports (WorkspaceRow). The screen
// keeps no workspace config of its own; the server answers for it (ADR 0096).
type wsView struct {
	Directories []string
	Model       string
	Models      []string
	Tools       []string
	Backend     string
	Caps        []string
	Allow       []string
}

// holds reports whether dir is one of the workspace's directories or below one.
func (w *wsView) holds(dir string) bool {
	for _, f := range w.Directories {
		if dir == f || strings.HasPrefix(dir, f+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// viewsOf maps the workspaces of an overview answer to the screen's view.
func viewsOf(rows []WorkspaceRow) map[string]*wsView {
	out := map[string]*wsView{}
	for _, r := range rows {
		out[r.Name] = &wsView{Directories: r.Dirs, Caps: r.Policy.Capabilities, Allow: r.Policy.Allow,
			Model: r.Model, Models: r.Models, Tools: r.Tools, Backend: r.Backend}
	}
	return out
}

// wsNames is the set of the workspaces the screen knows, by name.
func (m home) wsNames() map[string]bool {
	out := map[string]bool{}
	for n, w := range m.ws {
		out[n] = w != nil
	}
	return out
}

// viewOf is the screen's view of the workspaces: the server's answer
// (overviewRead sets views). An overview made in memory (a test) without
// views gets them from its config, the same way.
func (o *overview) viewOf() map[string]*wsView {
	if o.views != nil || o.c == nil {
		return o.views
	}
	out := map[string]*wsView{}
	for n, w := range o.c.Workspaces {
		out[n] = &wsView{Directories: w.Directories, Caps: w.Policy.Capabilities, Allow: w.Policy.Network.Allow,
			Model: w.Model, Models: w.Models, Tools: w.Policy.Tools, Backend: w.SandboxBackend}
	}
	return out
}
