package workspace

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Breee/z3r0/internal/core"

	"go.yaml.in/yaml/v3"
)

// Workspaces (docs/spec/workspaces.md): a workspace is one sandbox with its
// directories. The config holds names and directory paths only, never secrets.

type Workspace struct {
	Directories []string `yaml:"directories"`
	// Policy is everything the workspace may do: capabilities, egress hosts
	// and forge tools. It is the only source of permissions (ADR 0082).
	Policy Policy `yaml:"policy,omitempty"`
	// Tools is the old place of the forge tools. It is refused, with the
	// name of the new key (ADR 0082).
	Tools []string `yaml:"tools,omitempty"`
	// Instructions are files and Skills are directories holding a SKILL.md; both
	// are copied read-only into the sandbox (ADR 0049).
	Instructions []string `yaml:"instructions,omitempty"`
	Skills       []string `yaml:"skills,omitempty"`
	// Models are the models the workspace's agents may use through the
	// model proxy: "provider/model" or "provider/*" (ADR 0049).
	Models []string `yaml:"models,omitempty"`
	// Model is the default model of the workspace: one of Models (ADR 0054).
	Model string `yaml:"model,omitempty"`
	// Runtime is the sandbox runtime chosen at the first up; empty means the
	// default (ADR 0061).
	Runtime string `yaml:"runtime,omitempty"`
}

// Policy is the permission set of one workspace (ADR 0082). Capabilities are
// what the agent may do; Network.Allow are the extra egress hosts; Tools are
// the forge MCP tools: "default" or tool names. Empty means none.
type Policy struct {
	Capabilities []string `yaml:"capabilities,omitempty"`
	Network      struct {
		Allow []string `yaml:"allow,omitempty"`
	} `yaml:"network,omitempty"`
	Tools []string `yaml:"tools,omitempty"`
}

// Parts are the opt-in services next to the sandbox (ADR 0049).
type Parts struct {
	Models string `yaml:"models,omitempty"`
}

type Config struct {
	// Current is accepted only so an old config still loads. It is never used
	// and Save drops it; a directory's own choice replaced it (ADR 0080).
	Current string `yaml:"current,omitempty"`
	Parts   Parts  `yaml:"parts,omitempty"`
	// Providers are the model providers behind the model proxy.
	Providers []string `yaml:"providers,omitempty"`
	// ProviderKeys names, per provider that takes a key, the command that
	// prints it. The key itself is in no file of zero (ADR 0056).
	ProviderKeys map[string]string `yaml:"provider_keys,omitempty"`
	// Endpoints are the user's own LiteLLMs behind the model proxy; the key
	// of each is the command in provider_keys.<name> (ADR 0072).
	Endpoints  []core.Endpoint       `yaml:"endpoints,omitempty"`
	Workspaces map[string]*Workspace `yaml:"workspaces"`
	// IDs maps each workspace name to its fixed ID (ADR 0077); zero keeps
	// it in its state, not in this file.
	IDs map[string]string `yaml:"-"`
}

var NameRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func Path() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "zero", "config.yaml")
}

func Load() (*Config, error) {
	c := &Config{}
	b, err := os.ReadFile(Path())
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if len(bytes.TrimSpace(b)) > 0 {
		dec := yaml.NewDecoder(bytes.NewReader(b))
		dec.KnownFields(true)
		if err := dec.Decode(c); err != nil {
			if strings.Contains(err.Error(), "field folders not found") {
				return nil, fmt.Errorf("%s: the key folders is now directories; rename it", Path())
			}
			return nil, fmt.Errorf("%s: %w", Path(), err)
		}
	}
	if c.Workspaces == nil {
		c.Workspaces = map[string]*Workspace{}
	}
	if err := c.loadDropins(); err != nil {
		return nil, err
	}
	if err := c.CheckModels(); err != nil {
		return nil, fmt.Errorf("%s: %w", Path(), err)
	}
	for name, w := range c.Workspaces {
		if err := ValidName(name); err != nil {
			return nil, fmt.Errorf("%s: %w", Path(), err)
		}
		if w == nil || len(w.Directories) == 0 {
			return nil, fmt.Errorf("%s: workspace %q needs at least one directory", Path(), name)
		}
		if w.Runtime != "" && !slices.Contains(core.Runtimes, w.Runtime) {
			return nil, fmt.Errorf("%s: workspace %s: runtime %q is not allowed; use %s", Path(), name, w.Runtime, strings.Join(core.Runtimes, ", "))
		}
	}
	return c, nil
}

// DropinDir holds workspaces in their own files, one workspace per file
// (ADR 0074). The file's base name is the workspace name.
func DropinDir() string {
	return filepath.Join(filepath.Dir(Path()), "workspaces.d")
}

// loadDropins reads workspaces.d/<name>.yaml. Any other file there, a name
// defined both inline and as a file, or a bad entry is a hard error naming
// the paths; there is no merge and no fallback.
func (c *Config) loadDropins() error {
	entries, err := os.ReadDir(DropinDir())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		file := filepath.Join(DropinDir(), e.Name())
		base, ok := strings.CutSuffix(e.Name(), ".yaml")
		if !ok || e.IsDir() {
			return fmt.Errorf("%s: only <name>.yaml files belong in %s", file, DropinDir())
		}
		if err := ValidName(base); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		if _, dup := c.Workspaces[base]; dup {
			return fmt.Errorf("workspace %s is defined in %s and in %s; keep one", base, Path(), file)
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		var w Workspace
		dec := yaml.NewDecoder(bytes.NewReader(b))
		dec.KnownFields(true)
		if err := dec.Decode(&w); err != nil && err.Error() != "EOF" {
			return fmt.Errorf("%s: %w", file, err)
		}
		if len(w.Directories) == 0 {
			return fmt.Errorf("%s: workspace %q needs at least one directory", file, base)
		}
		if w.Runtime != "" && !slices.Contains(core.Runtimes, w.Runtime) {
			return fmt.Errorf("%s: runtime %q is not allowed; use %s", file, w.Runtime, strings.Join(core.Runtimes, ", "))
		}
		c.Workspaces[base] = &w
	}
	return nil
}

func (c *Config) Save() error {
	c.Current = ""
	b, err := c.encode()
	if err != nil {
		return err
	}
	p := Path()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// encode writes the config over the existing file as a node tree: zero sets
// the keys it owns and leaves every other comment and key where it is
// (ADR 0074). Workspaces that live in workspaces.d/ are not written here.
func (c *Config) encode() ([]byte, error) {
	var doc yaml.Node
	if old, err := os.ReadFile(Path()); err == nil && len(bytes.TrimSpace(old)) > 0 {
		if err := yaml.Unmarshal(old, &doc); err != nil {
			return nil, fmt.Errorf("%s: %w", Path(), err)
		}
	}
	if doc.Kind != yaml.DocumentNode {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := doc.Content[0]

	fresh := &Config{Parts: c.Parts, Providers: c.Providers, ProviderKeys: c.ProviderKeys, Endpoints: c.Endpoints}
	ws := map[string]*Workspace{}
	for name, w := range c.Workspaces {
		if _, file := dropinOf(name); !file {
			ws[name] = w
		}
	}
	owned := map[string]any{"parts": fresh.Parts, "providers": fresh.Providers, "provider_keys": fresh.ProviderKeys, "endpoints": fresh.Endpoints}
	for key, v := range owned {
		var val yaml.Node
		if err := val.Encode(v); err != nil {
			return nil, err
		}
		setKey(root, key, &val)
	}
	if err := mergeWorkspaces(root, ws); err != nil {
		return nil, err
	}
	// Key current was accepted for old configs only and is never written.
	deleteKey(root, "current")
	return yaml.Marshal(&doc)
}

// dropinOf reports whether a workspace is in its own file (ADR 0074).
func dropinOf(name string) (string, bool) {
	_, err := os.Stat(filepath.Join(DropinDir(), name+".yaml"))
	return filepath.Join(DropinDir(), name+".yaml"), err == nil
}

// setKey sets key in a mapping node; an existing key keeps its position and
// its comments, a new key is appended.
func setKey(m *yaml.Node, key string, val *yaml.Node) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			val.HeadComment = m.Content[i+1].HeadComment
			val.LineComment = m.Content[i+1].LineComment
			m.Content[i+1] = val
			return
		}
	}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, val)
}

// mergeWorkspaces updates the workspaces mapping in place: an entry that
// exists keeps its comments and only its changed fields are replaced, a new
// entry is appended, and an entry the config no longer has is removed.
func mergeWorkspaces(root *yaml.Node, ws map[string]*Workspace) error {
	var wsNode *yaml.Node
	for i := 0; i+1 < len(root.Content); i += 2 {
		if root.Content[i].Value == "workspaces" {
			wsNode = root.Content[i+1]
		}
	}
	if wsNode == nil || wsNode.Kind != yaml.MappingNode {
		var val yaml.Node
		if err := val.Encode(ws); err != nil {
			return err
		}
		setKey(root, "workspaces", &val)
		return nil
	}
	for i := 0; i+1 < len(wsNode.Content); {
		if _, keep := ws[wsNode.Content[i].Value]; !keep {
			wsNode.Content = append(wsNode.Content[:i], wsNode.Content[i+2:]...)
			continue
		}
		i += 2
	}
	for name, w := range ws {
		var fresh yaml.Node
		if err := fresh.Encode(w); err != nil {
			return err
		}
		old := mappingValue(wsNode, name)
		if old == nil {
			fresh.HeadComment = "created by zero"
			setKey(wsNode, name, &fresh)
			continue
		}
		mergeMapping(old, &fresh)
	}
	return nil
}

// mappingValue returns the value node of key in mapping m, or nil.
func mappingValue(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// mergeMapping updates the keys of old from fresh: keys that stay keep their
// key nodes and comments, keys that are gone are removed.
func mergeMapping(old, fresh *yaml.Node) {
	if old.Kind != yaml.MappingNode || fresh.Kind != yaml.MappingNode {
		*old = *fresh
		return
	}
	for i := 0; i+1 < len(old.Content); {
		if mappingValue(fresh, old.Content[i].Value) == nil {
			old.Content = append(old.Content[:i], old.Content[i+2:]...)
			continue
		}
		i += 2
	}
	for i := 0; i+1 < len(fresh.Content); i += 2 {
		setKey(old, fresh.Content[i].Value, fresh.Content[i+1])
	}
}

func deleteKey(m *yaml.Node, key string) {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
			return
		}
	}
}

// Name turns a directory name into a workspace name.
func Name(base string) string {
	n := strings.Trim(strings.TrimPrefix(SandboxName(base), "zero-"), "-")
	if len(n) > MaxNameLen {
		n = strings.Trim(n[:MaxNameLen], "-")
	}
	return n
}

// At lists the workspaces that have a directory containing dir.
func (c *Config) At(dir string) []string {
	var names []string
	for name, w := range c.Workspaces {
		for _, f := range w.Directories {
			if dir == f || strings.HasPrefix(dir, f+string(filepath.Separator)) {
				names = append(names, name)
				break
			}
		}
	}
	sort.Strings(names)
	return names
}

// Resolve picks the workspace: -c, ZERO_CONTEXT, the one workspace holding
// cwd, then the workspace remembered for that directory. Several unremembered
// workspaces need an interactive choice by Open; an empty name without error
// means there is none.
func (c *Config) Resolve(flag, env, cwd string) (name, source string, err error) {
	for _, pick := range []struct{ name, source string }{{flag, "flag"}, {env, "env"}} {
		if pick.name == "" {
			continue
		}
		if c.Workspaces[pick.name] == nil {
			return "", "", fmt.Errorf("no workspace %q (zero workspace lists them)", pick.name)
		}
		return pick.name, pick.source, nil
	}
	here := c.At(cwd)
	switch len(here) {
	case 0:
		return "", "", nil
	case 1:
		return here[0], "cwd", nil
	}
	remembered, err := DirectoryChoice(cwd)
	if err != nil {
		return "", "", err
	}
	if slices.Contains(here, remembered) {
		return remembered, "remembered", nil
	}
	return "", "", fmt.Errorf("%s is in workspaces %s; name one: zero -c NAME …", cwd, strings.Join(here, ", "))
}

// Adopt registers a sandbox made before workspaces existed: state for the
// repo around cwd, but no config entry.
func (c *Config) Adopt(top string) bool {
	name := Name(filepath.Base(top))
	if top == "" || name == "" || c.Workspaces[name] != nil || len(c.At(top)) > 0 {
		return false
	}
	if _, err := os.Stat(filepath.Join(core.StateRoot(), "zero-"+name)); err != nil {
		return false
	}
	c.Workspaces[name] = &Workspace{Directories: []string{top}}
	return true
}
