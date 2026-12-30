package zero

import "github.com/Breee/z3r0/internal/workspace"

// viewsOfConfig is viewsOf for a config read in a test: the same view the
// server's row would give.
func viewsOfConfig(ws map[string]*workspace.Workspace) map[string]*wsView {
	out := map[string]*wsView{}
	for n, w := range ws {
		out[n] = &wsView{Directories: w.Directories, Caps: w.Policy.Capabilities, Allow: w.Policy.Network.Allow,
			Model: w.Model, Models: w.Models, Tools: w.Policy.Tools, Backend: w.SandboxBackend}
	}
	return out
}
