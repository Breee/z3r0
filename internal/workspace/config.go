package workspace

import (
	"bytes"
	"fmt"

	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/Breee/z3r0/internal/core"

	"go.yaml.in/yaml/v3"
)

// Workspaces (docs/spec/workspaces.md): a workspace is one sandbox with its
// directories. The config holds names and directory paths only, never secrets.

// Encoding keeps an explicit empty models list: `models: []` means no models,
// and without the key the reload reads every model of the user (ADR 0105).
func (w Workspace) MarshalYAML() (any, error) {
	type plain Workspace
	var n yaml.Node
	if err := n.Encode(plain(w)); err != nil {
		return nil, err
	}
	if w.ModelsSet && len(w.Models) == 0 && n.Kind == yaml.MappingNode {
		n.Content = append(n.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "models"},
			&yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"})
	}
	return &n, nil
}

// Decoding a workspace records whether the models key is in the file: the
// default is every model of the user, an explicit list (even empty) is exact.
func (w *Workspace) UnmarshalYAML(n *yaml.Node) error {
	type plain Workspace
	var p plain
	// strict here too: an unknown key (folders) is an error, not ignored
	if err := n.Decode(&p); err != nil {
		return err
	}
	if err := strictKeys(n, Workspace{}); err != nil {
		return err
	}
	*w = Workspace(p)
	w.ModelsSet = false
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "models" {
			w.ModelsSet = true
		}
	}
	return nil
}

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
	// Models are the exact model names, as the external LiteLLM lists them,
	// the workspace's agents may use (ADR 0105). Without the key, with litellm
	// set, the workspace gets every model the user can use (ModelsSet false).
	// An explicit empty list means no models.
	Models []string `yaml:"models,omitempty"`
	// ModelsSet records that the models key is in the file, so that an empty
	// list is told apart from no key. Set by the decoder only.
	ModelsSet bool `yaml:"-"`
	// Model is the default model of the workspace: one of Models (ADR 0054).
	Model string `yaml:"model,omitempty"`
	// SandboxBackend is the sandbox backend chosen at the first up; empty means
	// the default (ADR 0061). One of core.Runtimes.
	SandboxBackend string `yaml:"sandbox_backend,omitempty"`
	// Image is the sandbox base image of the workspace: any image reference.
	// Empty means the built-in dev image. Exclusive with Build (ADR 0083).
	Image string `yaml:"image,omitempty"`
	// Build makes the sandbox base image from a Containerfile or Dockerfile
	// (docs/content/docs/custom-image.md). Exclusive with Image.
	Build *Build `yaml:"build,omitempty"`
	// BuildApproved is the sha256 of the Containerfile the user approved with
	// zero -w NAME up --approve. Empty: no build approved yet.
	BuildApproved string `yaml:"build_approved,omitempty"`
}

// Build is how the sandbox image of a workspace is built. The short form
// `build: .` sets only Context; the long form sets the rest (Compose and
// devcontainer.json names). Relative paths resolve against the workspace's
// first directory.
type Build struct {
	Context    string            `yaml:"context,omitempty"`
	Dockerfile string            `yaml:"dockerfile,omitempty"`
	Args       map[string]string `yaml:"args,omitempty"`
	Target     string            `yaml:"target,omitempty"`
}

// UnmarshalYAML reads a scalar as the context, or a mapping as the long form.
func (b *Build) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		if n.Value == "" {
			return fmt.Errorf("build needs a context path, for example build: .")
		}
		*b = Build{Context: n.Value}
		return nil
	}
	type plain Build
	var p plain
	if err := n.Decode(&p); err != nil {
		return err
	}
	*b = Build(p)
	return nil
}

// MarshalYAML writes the short form when only the context is set.
func (b Build) MarshalYAML() (any, error) {
	if b.Dockerfile == "" && len(b.Args) == 0 && b.Target == "" && b.Context != "" {
		return b.Context, nil
	}
	type plain Build
	return plain(b), nil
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
	// MCPServers are remote MCP servers behind zero's host relay (ADR 0098).
	// A new server or tool is a question at zero up (ADR 0096).
	MCPServers []core.MCPServer `yaml:"mcp_servers,omitempty"`
}

type Config struct {
	// MCPTokens names, per MCP server, the command that prints its token on
	// this machine (ADR 0099). Personal only: refused in the team config.
	MCPTokens map[string]string `yaml:"mcp_tokens,omitempty"`
	// Endpoints are the user's own LiteLLMs behind the model proxy; the key of
	// each comes from its sign-in (ADR 0072, ADR 0105).
	Endpoints []core.Endpoint `yaml:"endpoints,omitempty"`
	// LiteLLM is the URL of an external LiteLLM (ADR 0105). Set, the model
	// path mints one narrow key per workspace there, after `zero auth login
	// litellm`; the bundled proxy is not started. Personal only.
	LiteLLM    string                `yaml:"litellm,omitempty"`
	Workspaces map[string]*Workspace `yaml:"workspaces"`
	// IDs maps each workspace name to its fixed ID (ADR 0077); zero keeps
	// it in its state, not in this file.
	IDs map[string]string `yaml:"-"`
	// local names the workspaces that live in the machine-local file (see
	// LocalPath). They are auto-created by zero, never in the team config.
	local map[string]bool
}

var NameRe = regexp.MustCompile(`^[a-z0-9-]{1,40}$`)

func Path() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(dir, "zero", "config.yaml")
}

// LocalPath is the machine-local file that holds the workspaces zero creates
// by itself (an auto-created or adopted workspace). It is machine state, so it
// lives in the state dir, outside the team config repo (ADR 0089, point 5).
// It is not workspaces.yaml: that file is the ID map (ADR 0077).
func LocalPath() string {
	return filepath.Join(core.StateRoot(), "local.yaml")
}

// loadLocal reads the machine-local workspaces. A name also defined in the
// team config is a hard error naming both paths.
func (c *Config) loadLocal() error {
	b, err := os.ReadFile(LocalPath())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc struct {
		Workspaces map[string]*Workspace `yaml:"workspaces"`
		MCPTokens  map[string]string     `yaml:"mcp_tokens"`
		LiteLLM    string                `yaml:"litellm"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&doc); err != nil && err.Error() != "EOF" {
		if strings.Contains(err.Error(), "field parts not found") {
			return removedPartsError(LocalPath())
		}
		return fmt.Errorf("%s: %w", LocalPath(), err)
	}
	c.MCPTokens = doc.MCPTokens
	if doc.LiteLLM != "" {
		c.LiteLLM = doc.LiteLLM
	}
	for name, w := range doc.Workspaces {
		if err := ValidName(name); err != nil {
			return fmt.Errorf("%s: %w", LocalPath(), err)
		}
		if w == nil || len(w.Directories) == 0 {
			return fmt.Errorf("%s: workspace %q needs at least one directory", LocalPath(), name)
		}
		if _, dup := c.Workspaces[name]; dup {
			return fmt.Errorf("workspace %s is defined in %s and in %s; keep one", name, LocalPath(), Path())
		}
		if c.local == nil {
			c.local = map[string]bool{}
		}
		c.Workspaces[name] = w
		c.local[name] = true
	}
	return nil
}

// IsLocal reports whether workspace name lives in the machine-local file.
func (c *Config) IsLocal(name string) bool { return c.local[name] }

// AddLocal adds a workspace zero created itself; it is saved to LocalPath.
func (c *Config) AddLocal(name string, w *Workspace) {
	if c.local == nil {
		c.local = map[string]bool{}
	}
	c.Workspaces[name] = w
	c.local[name] = true
}

// RenameLocal moves a machine-local workspace from old to new.
func (c *Config) RenameLocal(old, new string) {
	if c.local[old] {
		delete(c.local, old)
		c.local[new] = true
	}
}

// saveLocal writes the machine-local workspaces. The file is removed when none
// is left; it is only written when its content changed.
func (c *Config) saveLocal() error {
	out := map[string]*Workspace{}
	for name := range c.local {
		if w := c.Workspaces[name]; w != nil {
			out[name] = w
		}
	}
	p := LocalPath()
	if len(out) == 0 && len(c.MCPTokens) == 0 && c.LiteLLM == "" {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	b, err := yaml.Marshal(struct {
		Workspaces map[string]*Workspace `yaml:"workspaces,omitempty"`
		MCPTokens  map[string]string     `yaml:"mcp_tokens,omitempty"`
		LiteLLM    string                `yaml:"litellm,omitempty"`
	}{out, c.MCPTokens, c.LiteLLM})
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, b) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return writeAtomic(p, b)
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
			if strings.Contains(err.Error(), "field parts not found") {
				return nil, removedPartsError(Path())
			}
			return nil, fmt.Errorf("%s: %w", Path(), err)
		}
	}
	if c.Workspaces == nil {
		c.Workspaces = map[string]*Workspace{}
	}
	if len(c.MCPTokens) > 0 {
		return nil, teamMCPTokensRefusal(Path(), LocalPath())
	}
	if c.LiteLLM != "" {
		return nil, teamLiteLLMRefusal(Path(), LocalPath())
	}
	if err := c.loadDropins(); err != nil {
		return nil, err
	}
	if err := c.loadLocal(); err != nil {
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
		if w.SandboxBackend != "" && !slices.Contains(core.Runtimes, w.SandboxBackend) {
			return nil, fmt.Errorf("%s: workspace %s: sandbox_backend %q is not allowed; use %s", Path(), name, w.SandboxBackend, strings.Join(core.Runtimes, ", "))
		}
		if err := checkDirectoryPaths(w.Directories); err != nil {
			return nil, fmt.Errorf("%s: workspace %s: %w", Path(), name, err)
		}
		if err := checkImage(name, w); err != nil {
			return nil, fmt.Errorf("%s: %w", Path(), err)
		}
	}
	return c, nil
}

// checkImage refuses an image reference with spaces, image and build set
// together, and a build with no context. The error names the workspace.
func checkImage(name string, w *Workspace) error {
	if w.Image != "" && w.Build != nil {
		return fmt.Errorf("workspace %s: image and build are exclusive; keep one", name)
	}
	if strings.ContainsAny(w.Image, " \t\r\n") {
		return fmt.Errorf("workspace %s: image %q has spaces; give one image reference", name, w.Image)
	}
	if w.Build != nil && w.Build.Context == "" {
		return fmt.Errorf("workspace %s: build needs a context; use build: .", name)
	}
	return nil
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
		if w.SandboxBackend != "" && !slices.Contains(core.Runtimes, w.SandboxBackend) {
			return fmt.Errorf("%s: sandbox_backend %q is not allowed; use %s", file, w.SandboxBackend, strings.Join(core.Runtimes, ", "))
		}
		if err := checkImage(base, &w); err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		c.Workspaces[base] = &w
	}
	return nil
}

// Save writes the team config (config.yaml) and the machine-local workspaces
// (LocalPath). config.yaml is rewritten only when its data changes, so a save
// that changes only machine-local state leaves the team repo's tree clean
// (ADR 0089, point 5).
func (c *Config) Save() error {
	b, err := c.encode()
	if err != nil {
		return err
	}
	p := Path()
	old, rerr := os.ReadFile(p)
	if rerr != nil && !os.IsNotExist(rerr) {
		return rerr
	}
	if !sameContent(old, b) && !(rerr != nil && emptyTeam(b)) {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		if err := writeAtomic(p, b); err != nil {
			return err
		}
	}
	return c.saveLocal()
}

// sameContent reports whether two YAML documents hold the same data. The
// encoder may re-indent a file the user wrote; a save that changes no data
// must not rewrite the team config, or the tree goes dirty (ADR 0089).
func sameContent(a, b []byte) bool {
	var x, y any
	if yaml.Unmarshal(a, &x) != nil || yaml.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(x, y)
}

// emptyTeam reports whether a config.yaml that does not exist yet would hold
// nothing: the encoded doc has no keys at all. Then zero writes no file.
func emptyTeam(b []byte) bool {
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil || len(doc.Content) == 0 {
		return true
	}
	return len(doc.Content[0].Content) == 0
}

// encode writes the config over the existing file as a node tree: zero sets
// the keys it owns and leaves every other comment and key where it is
// (ADR 0074). Workspaces that live in workspaces.d/ or in LocalPath are not
// written here.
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

	fresh := &Config{Endpoints: c.Endpoints}
	ws := map[string]*Workspace{}
	for name, w := range c.Workspaces {
		if _, file := dropinOf(name); !file && !c.local[name] {
			ws[name] = w
		}
	}
	owned := map[string]any{"endpoints": fresh.Endpoints}
	for key, v := range owned {
		var val yaml.Node
		if err := val.Encode(v); err != nil {
			return nil, err
		}
		// an empty key zero does not own yet is not added: it would dirty the
		// team config on a save that changed only machine-local state.
		if mappingValue(root, key) == nil && isEmptyNode(&val) {
			continue
		}
		setKey(root, key, &val)
	}
	if err := mergeWorkspaces(root, ws); err != nil {
		return nil, err
	}
	return yaml.Marshal(&doc)
}

// isEmptyNode reports whether an encoded value is empty: {}, [] or null.
func isEmptyNode(n *yaml.Node) bool {
	switch n.Kind {
	case yaml.MappingNode, yaml.SequenceNode:
		return len(n.Content) == 0
	case yaml.ScalarNode:
		return n.Tag == "!!null"
	}
	return false
}

// FileOf is the file that holds workspace name: its workspaces.d file when it
// has one, else the config file (ADR 0074). dropin reports which.
func FileOf(name string) (file string, dropin bool) {
	if f, dropin := dropinOf(name); dropin {
		return f, true
	}
	return Path(), false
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
	if wsNode == nil && len(ws) == 0 {
		return nil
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

// Name turns a directory name into a workspace name.
func Name(base string) string {
	n := strings.Trim(strings.TrimPrefix(SandboxName(base), "zero-"), "-")
	if len(n) > MaxNameLen {
		n = strings.Trim(n[:MaxNameLen], "-")
	}
	return n
}

// Holds reports whether dir is one of the workspace's directories or inside one.
func (w *Workspace) Holds(dir string) bool {
	for _, f := range w.Directories {
		if dir == f || strings.HasPrefix(dir, f+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// At lists the workspaces that have a directory containing dir, by name.
func (c *Config) At(dir string) []string {
	var names []string
	for name, w := range c.Workspaces {
		if w.Holds(dir) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// SetBuildApproved records the sha256 of the Containerfile the user approved
// for the workspace's build (zero -w NAME up --approve). It goes to the
// workspace's own file when it has one, else to config.yaml.
func (c *Config) SetBuildApproved(name, sum string) error {
	w := c.Workspaces[name]
	if w == nil {
		return fmt.Errorf("no workspace %s", name)
	}
	w.BuildApproved = sum
	file, drop := dropinOf(name)
	if !drop {
		return c.Save()
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(b, &doc); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return fmt.Errorf("%s: not a workspace", file)
	}
	var val yaml.Node
	if err := val.Encode(sum); err != nil {
		return err
	}
	setKey(doc.Content[0], "build_approved", &val)
	out, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	return writeAtomic(file, out)
}

// writeAtomic replaces path with b: a temp file of its own in the same
// directory (concurrent writers must not share one temp name), then a rename.
// WriteAtomic replaces path with b: a temp file in the same directory, then
// a rename, so a reader sees the old file or the new one. The mode of an
// existing file is kept; a new file is 0600.
func WriteAtomic(path string, b []byte) error {
	return writeAtomic(path, b)
}

func writeAtomic(path string, b []byte) error {
	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // no-op once renamed
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// IsLocalFile reports whether workspace name is defined in the machine-local
// file (LocalPath) and not in the team config.
func IsLocalFile(name string) bool {
	b, err := os.ReadFile(LocalPath())
	if err != nil {
		return false
	}
	var doc struct {
		Workspaces map[string]any `yaml:"workspaces"`
	}
	if yaml.Unmarshal(b, &doc) != nil {
		return false
	}
	_, ok := doc.Workspaces[name]
	return ok
}

// checkDirectoryPaths refuses a directory that is a system path or a secret
// location (after symlinks). The sandbox reads a directory into it (ADR 0039).
func checkDirectoryPaths(dirs []string) error {
	for _, d := range dirs {
		real, err := filepath.EvalSymlinks(d)
		if err != nil {
			continue // missing directories are reported where they are used
		}
		if real == "/" || strings.HasPrefix(real, "/etc") || strings.HasPrefix(real, "/var") || strings.HasPrefix(real, "/usr") {
			return fmt.Errorf("directory %s is a system path; name a project directory", d)
		}
		for _, part := range strings.Split(filepath.ToSlash(real), "/") {
			switch strings.ToLower(part) {
			case ".ssh", ".aws", ".kube", ".gnupg", ".docker", ".azure", ".terraform":
				return fmt.Errorf("directory %s is a secret location (%s)", d, part)
			}
		}
	}
	return nil
}

// removedPartsError names the fix for a config that still has the parts key,
// which ADR 0105 removed. The line is not read: the user deletes it.
func removedPartsError(file string) error {
	return fmt.Errorf("%s: the parts key was removed (ADR 0105): delete the parts line from this file, then set the external LiteLLM with: zero config set --global litellm https://YOUR-LITELLM", file)
}

// strictKeys refuses a key of the mapping n that the struct v does not have.
func strictKeys(n *yaml.Node, v any) error {
	known := map[string]bool{}
	t := reflect.TypeOf(v)
	for i := 0; i < t.NumField(); i++ {
		tag := t.Field(i).Tag.Get("yaml")
		name := strings.Split(tag, ",")[0]
		if name == "" {
			name = strings.ToLower(t.Field(i).Name)
		}
		if name != "-" {
			known[name] = true
		}
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if k := n.Content[i].Value; !known[k] {
			return fmt.Errorf("line %d: field %s not found in type workspace.Workspace", n.Content[i].Line, k)
		}
	}
	return nil
}
