package zero

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/workspace"
)

// The keys of zero config (#404). One table drives every verb: its level says
// which file and scope a key belongs to, its kind says whether it is a list or
// a single value, and its path is where it sits in the file. The workspace's
// keys live under workspaces.<name> (or in its own drop-in file); global keys
// sit at the top of config.yaml.

type keyLevel int

const (
	levelWorkspace keyLevel = iota
	levelGlobal
)

// setting is one key: list (add/remove/set) or value (set/unset only).
type setting struct {
	name  string
	level keyLevel
	list  bool
	// path is the key's path below the workspace entry (workspace keys) or
	// below the top level (global keys).
	path []string
}

var settings = []setting{
	{name: "capabilities", level: levelWorkspace, list: true, path: []string{"policy", "capabilities"}},
	{name: "network.allow", level: levelWorkspace, list: true, path: []string{"policy", "network", "allow"}},
	{name: "tools", level: levelWorkspace, list: true, path: []string{"policy", "tools"}},
	{name: "instructions", level: levelWorkspace, list: true, path: []string{"instructions"}},
	{name: "skills", level: levelWorkspace, list: true, path: []string{"skills"}},
	{name: "model", level: levelWorkspace, path: []string{"model"}},
	{name: "sandbox_backend", level: levelWorkspace, path: []string{"sandbox_backend"}},
	{name: "image", level: levelWorkspace, path: []string{"image"}},
	{name: "providers", level: levelGlobal, list: true, path: []string{"providers"}},
	{name: "parts.models", level: levelGlobal, path: []string{"parts", "models"}},
	{name: "litellm", level: levelGlobal, path: []string{"litellm"}},
}

// providerKeyPrefix names the global keys provider_keys.<provider>: the command
// that prints a provider's key. One per provider, so find builds them.
const providerKeyPrefix = "provider_keys."

// mcpTokenPrefix names the global keys mcp_tokens.<server>: the command that
// prints an MCP server's token on this machine (ADR 0099). Personal only.
const mcpTokenPrefix = "mcp_tokens."

// find returns the key named name. A provider key is named
// provider_keys.<provider>; it is a global single value.
func find(name string) (setting, bool) {
	for _, k := range settings {
		if k.name == name {
			return k, true
		}
	}
	if p, ok := strings.CutPrefix(name, providerKeyPrefix); ok && p != "" {
		// A built-in provider, or an endpoint's name (the team config's
		// endpoints: entry, ADR 0072); the endpoint is checked there.
		_, known := core.KeyProviders[p]
		if !known && !core.EndpointNameRe.MatchString(p) {
			return setting{}, false
		}
		return setting{name: name, level: levelGlobal, path: []string{"provider_keys", p}}, true
	}
	if s, ok := strings.CutPrefix(name, mcpTokenPrefix); ok && core.MCPServerNameOK(s) {
		return setting{name: name, level: levelGlobal, path: []string{"mcp_tokens", s}}, true
	}
	return setting{}, false
}

// suggest is the known key nearest to name (edit distance up to 2), or "".
func suggest(name string) string {
	best, bestD := "", 3
	for _, k := range settings {
		if d := distance(name, k.name); d < bestD {
			best, bestD = k.name, d
		}
	}
	return best
}

// distance is the Levenshtein distance of two short strings.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// keyNames lists the known keys, for the error that names them.
func keyNames() string {
	names := make([]string, 0, len(settings)+1)
	for _, k := range settings {
		names = append(names, k.name)
	}
	names = append(names, providerKeyPrefix+"<"+strings.Join(providerNames(), "|")+">", mcpTokenPrefix+"<server>")
	return strings.Join(names, ", ")
}

// checkKey refuses an unknown key, naming the nearest one, and a key used at
// the wrong level, naming the command that is right.
func checkKey(name string, global bool, ws string) (setting, error) {
	k, ok := find(name)
	if !ok {
		if name == "build" || name == "endpoints" {
			return setting{}, fmt.Errorf("%s is not a set key (ADR 0099): it is a nested block; change it with zero -w %s config edit", name, wsName(ws))
		}
		if s := suggest(name); s != "" {
			return setting{}, fmt.Errorf("unknown key %q: did you mean %s? keys: %s", name, s, keyNames())
		}
		return setting{}, fmt.Errorf("unknown key %q; keys: %s", name, keyNames())
	}
	switch {
	case k.level == levelGlobal && !global:
		return setting{}, fmt.Errorf("%s is a global key: use zero config set --global %s ...", name, name)
	case k.level == levelWorkspace && global:
		return setting{}, fmt.Errorf("%s is a workspace key: use zero -w %s config set %s ...", name, wsName(ws), name)
	}
	return k, nil
}

// wsName is the name a refusal shows for a workspace; a placeholder when none.
func wsName(ws string) string {
	if ws == "" {
		return "NAME"
	}
	return ws
}

// checkValue refuses a value the key does not take, before anything changes.
func checkValue(k setting, values []string) error {
	switch k.name {
	case "capabilities":
		for _, v := range values {
			if _, ok := policy.CapText[v]; !ok {
				return fmt.Errorf("unknown capability %q; one of: %s", v, strings.Join(capNames(), ", "))
			}
		}
	case "sandbox_backend":
		for _, v := range values {
			if !slices.Contains(backends(), v) {
				return fmt.Errorf("sandbox_backend %q is not allowed; use %s", v, strings.Join(backends(), ", "))
			}
		}
	case "providers":
		for _, v := range values {
			if !slices.Contains(core.ModelProviders, v) {
				return fmt.Errorf("unknown provider %q (one of: %s)", v, strings.Join(core.ModelProviders, ", "))
			}
		}
	case "parts.models":
		for _, v := range values {
			if v != workspace.PartLLM {
				return fmt.Errorf("parts.models: unknown value %q (%s, or unset it)", v, workspace.PartLLM)
			}
		}
	}
	return nil
}

// backends is the sandbox backends a workspace may name.
func backends() []string { return core.Runtimes }

// keyFile is the file a key's change goes to and the path of the key in it.
// A workspace key is in the workspace's drop-in file (top level), in
// local.yaml (machine-local) or in config.yaml; a global key is in config.yaml.
func keyFile(k setting, ws string) (file string, at []string, local bool) {
	if k.name == "litellm" {
		return workspace.LocalPath(), nil, true
	}
	if k.level == levelGlobal {
		return workspace.Path(), nil, false
	}
	file, dropin := workspace.FileOf(ws)
	if dropin {
		return file, nil, false
	}
	if workspace.IsLocalFile(ws) {
		return workspace.LocalPath(), []string{"workspaces", ws}, true
	}
	return workspace.Path(), []string{"workspaces", ws}, false
}

// keyPath is the full path of k in its file: the workspace prefix then k.path.
func keyPath(k setting, at []string) []string {
	return append(slices.Clone(at), k.path...)
}

// capNames lists the capabilities zero knows, sorted.
func capNames() []string {
	names := make([]string, 0, len(policy.CapText))
	for n := range policy.CapText {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

// providerNames are the providers that take a key (core.KeyProviders), sorted.
func providerNames() []string {
	names := make([]string, 0, len(core.KeyProviders))
	for p := range core.KeyProviders {
		names = append(names, p)
	}
	slices.Sort(names)
	return names
}
