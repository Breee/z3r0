package zero

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/guidance/hostfiles"
	"github.com/Breee/z3r0/internal/ops"
	"github.com/Breee/z3r0/internal/workspace"
)

// Workspaces (docs/spec/workspaces.md): a workspace is one sandbox with its
// directories. The config holds names and directory paths only, never secrets.

// loadConfig reads the config and checks what only zero's parts can check.
func loadConfig() (*workspace.Config, error) {
	c, err := loadConfigRaw()
	if err != nil {
		return nil, err
	}
	for n := range c.Workspaces {
		if id := workspace.Lookup(c.IDs, n); id != "" {
			c.IDs[n] = id
		}
	}
	return c, nil
}

// loadConfigRaw is loadConfig without giving new workspaces their IDs: for
// the commands that answer *workspace.Renamed.
func loadConfigRaw() (*workspace.Config, error) {
	c, err := workspace.Load()
	if err != nil {
		return nil, err
	}
	ids, err := workspace.IDs()
	if err != nil {
		return nil, err
	}
	c.IDs = ids
	for name, w := range c.Workspaces {
		for _, f := range w.Directories {
			if filepath.Base(f) == hostfiles.Dir {
				return nil, fmt.Errorf("%s: workspace %q: a directory cannot be named %s", workspace.Path(), name, hostfiles.Dir)
			}
		}
		if len(w.Tools) > 0 {
			return nil, fmt.Errorf("%s: workspace %q: tools: moved to policy.tools (ADR 0082)", workspace.Path(), name)
		}
		if _, err := mcpTools(w.Policy.Tools); err != nil {
			return nil, fmt.Errorf("%s: workspace %q: %w", workspace.Path(), name, err)
		}
		if err := core.CheckMCPServers(w.Policy.MCPServers); err != nil {
			return nil, fmt.Errorf("%s: workspace %q: %w", workspace.Path(), name, err)
		}
		if _, _, err := resolveGuidance(w); err != nil {
			return nil, fmt.Errorf("%s: workspace %q: %w", workspace.Path(), name, err)
		}
	}
	return c, nil
}

var guidance hostfiles.Provider

func resolveGuidance(w *workspace.Workspace) (instructions, skills []string, err error) {
	// A team-sourced path is checked before it is resolved: no secret-named
	// file, nothing that leaves the workspace's directories (ADR 0039).
	if err := checkGuidancePaths(append(slices.Clone(w.Instructions), w.Skills...), w.Directories); err != nil {
		return nil, nil, err
	}
	files, err := guidance.Instructions(w.Instructions)
	if err != nil {
		return nil, nil, err
	}
	dirs, err := guidance.Skills(w.Skills)
	if err != nil {
		return nil, nil, err
	}
	for _, file := range files {
		instructions = append(instructions, file.Path)
	}
	for _, dir := range dirs {
		skills = append(skills, dir.Path)
	}
	return instructions, skills, nil
}

func gitTop() string {
	top, err := core.Sh("git", "rev-parse", "--show-toplevel")
	if err != nil || top == "" {
		return ""
	}
	if p, err := core.RealPath(top); err == nil {
		return p
	}
	return top
}

// Open returns the sandbox of the workspace the command acts on (see
// selectWorkspace). With create, a missing workspace is made from the git repo
// around cwd.
func Open(flag string, create bool) (*Sandbox, error) {
	name, err := ResolveWorkspace(flag, create)
	if err != nil {
		return nil, err
	}
	c, err := loadConfig()
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "workspace: %s\n", name)
	s := sandboxOf(c, name)
	if s.Name == "" {
		return nil, fmt.Errorf("workspace %s has no sandbox yet; start it: zero -w %s up", name, name)
	}
	seen := map[string]string{}
	for _, f := range s.Directories {
		if _, err := os.Stat(f); err != nil {
			return nil, fmt.Errorf("directory %s is missing; restore it, or take it out of the workspace: zero -w %s workspace drop %s", f, name, f)
		}
		if other, ok := seen[filepath.Base(f)]; ok {
			return nil, fmt.Errorf("directories %s and %s have the same name; a workspace needs distinct directory names: rename one or put it in its own workspace (zero -w NAME workspace create PATH)", other, f)
		}
		seen[filepath.Base(f)] = f
	}
	return s, nil
}

func sandboxOf(c *workspace.Config, name string) *Sandbox {
	top := c.Workspaces[name].Directories[0]
	repo := filepath.Base(top)
	// The agent works in the first repo; a workspace of input directories only
	// has no checkout.
	dir := "/tmp/zero"
	for _, f := range c.Workspaces[name].Directories {
		if !isInput(f) {
			dir = sandboxDir(f)
			break
		}
	}
	tools, _ := mcpTools(c.Workspaces[name].Policy.Tools) // checked by loadConfig
	instr, skills, _ := resolveGuidance(c.Workspaces[name])
	id := c.IDs[name]
	state := ""
	if id != "" {
		state = filepath.Join(core.StateRoot(), id)
	}
	s := &Sandbox{
		Name:          id,
		Workspace:     name,
		Directories:   c.Workspaces[name].Directories,
		Tools:         tools,
		MCPServers:    c.Workspaces[name].Policy.MCPServers,
		Caps:          c.Workspaces[name].Policy.Capabilities,
		Allow:         c.Workspaces[name].Policy.Network.Allow,
		Instructions:  instr,
		Skills:        skills,
		Models:        c.Workspaces[name].Models,
		Model:         c.Workspaces[name].Model,
		Runtime:       c.Workspaces[name].SandboxBackend,
		Image:         c.Workspaces[name].Image,
		Build:         c.Workspaces[name].Build,
		BuildApproved: c.Workspaces[name].BuildApproved,
		Providers:     c.Providers,
		ProviderKeys:  c.ProviderKeys,
		LiteLLM:       c.LiteLLM,
		Repo:          repo,
		Top:           top,
		Dir:           dir,
		State:         state,
	}
	s.setGateway(stateGateway(s.State, s.Runtime))
	s.Host = s.rt().HostAlias(s.Name)
	return s
}

// sandboxDir is where a host directory lives inside the sandbox.
// repoRoot is where the repositories of a workspace are copied in the sandbox.
const repoRoot = "/tmp/zero"

func sandboxDir(top string) string {
	if isInput(top) {
		return inputMount + "/" + filepath.Base(top)
	}
	return repoRoot + "/" + filepath.Base(top)
}

// paths resolves the given directories, or cwd when none are given.
func paths(args []string) ([]string, error) {
	if len(args) == 0 {
		args = []string{"."}
	}
	var out []string
	for _, a := range args {
		p, err := core.RealPath(a)
		if err != nil {
			return nil, err
		}
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("%s is not a directory", a)
		}
		out = append(out, p)
	}
	return out, nil
}

// listed resolves the directories to take out of a workspace. A path that is in
// the workspace as written wins over what it links to now; a directory that no
// longer exists is matched the same way.
func listed(directories, args []string) ([]string, error) {
	if len(args) == 0 {
		args = []string{"."}
	}
	var out []string
	for _, a := range args {
		abs, err := filepath.Abs(a)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(directories, abs) {
			if p, err := core.RealPath(a); err == nil {
				abs = p
			}
		}
		out = append(out, abs)
	}
	return out, nil
}

// newNameErr says why name cannot be the name of a new workspace.
func newNameErr(ws map[string]*workspace.Workspace, name string) error {
	names := map[string]bool{}
	for n, w := range ws {
		names[n] = w != nil
	}
	return newNameErrIn(names, name)
}

// newNameErrIn is newNameErr over the names that exist (the screen's view has
// no config of its own): the same checks, from the names only.
func newNameErrIn(exists map[string]bool, name string) error {
	if name == "" {
		return fmt.Errorf("usage: zero -w NAME workspace create [PATH...]")
	}
	if err := workspace.ValidName(name); err != nil {
		return err
	}
	if exists[name] {
		return fmt.Errorf("workspace %s exists", name)
	}
	return nil
}

// Workspace implements `zero workspace ...`.
func Workspace(out io.Writer, flag string, args []string) error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "":
		return fmt.Errorf("zero workspace: name a verb: ls, create, inspect, add, drop, rename, rm")
	case "ls":
		names := make([]string, 0, len(c.Workspaces))
		for n := range c.Workspaces {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			fmt.Fprintf(out, "%-20s %s\n", n, strings.Join(c.Workspaces[n].Directories, " "))
		}
		return nil
	case "create":
		if err := newNameErr(c.Workspaces, flag); err != nil {
			return err
		}
		ps, err := paths(args)
		if err != nil {
			return err
		}
		c.Workspaces[flag] = &workspace.Workspace{Directories: ps}
		if err := ensureID(c, flag, true); err != nil {
			return err
		}
	case "add", "drop":
		name := flag
		if name == "" {
			return fmt.Errorf("no workspace selected; name one: zero -w NAME workspace %s [PATH...] (zero workspace ls lists them)", sub)
		}
		w := c.Workspaces[name]
		if w == nil {
			return fmt.Errorf("no workspace %s; create it: zero -w %s workspace create PATH [PATH...] (zero workspace ls lists them)", name, name)
		}
		ps, err := paths(args)
		if sub == "drop" {
			ps, err = listed(w.Directories, args)
		}
		if err != nil {
			return err
		}
		for _, p := range ps {
			i := slices.Index(w.Directories, p)
			switch {
			case sub == "add" && i < 0:
				w.Directories = append(w.Directories, p)
			case sub == "drop" && i < 0:
				return fmt.Errorf("%s is not in workspace %s (directories: %s); name one of them: zero -w %s workspace drop PATH", p, name, strings.Join(w.Directories, " "), name)
			case sub == "drop":
				if !isInput(p) || !core.FileExists(p) {
					if s := sandboxOf(c, name); s.exists() {
						fmt.Fprintf(out, "%s: unpushed: %s -> kept in sandbox, not reachable via token\n", sandboxDir(p), s.unpushedIn(p))
					}
				}
				w.Directories = slices.Delete(w.Directories, i, i+1)
			}
		}
		if len(w.Directories) == 0 {
			return fmt.Errorf("a workspace needs at least one directory; to delete the workspace: zero -w %s workspace rm", name)
		}
		fmt.Fprintf(out, "%s: %s\n", name, strings.Join(w.Directories, " "))
	case "rm":
		yes := slices.Contains(args, "-y")
		args = slices.DeleteFunc(args, func(a string) bool { return a == "-y" })
		if len(args) != 0 {
			return fmt.Errorf("zero -w NAME workspace rm takes no name; the workspace is chosen with -w: zero -w %s workspace rm", args[0])
		}
		if flag == "" {
			return fmt.Errorf("no workspace selected; name one: zero -w NAME workspace rm [-y] (zero workspace ls lists them)")
		}
		name := flag
		if c.Workspaces[name] == nil {
			return rmLeftover(out, c, name, yes)
		}
		if c.IDs[name] == "" {
			delete(c.Workspaces, name)
			fmt.Fprintf(out, "deleted workspace %s\n", name)
			return c.Save()
		}
		// the sandbox is the server's: its removal is the rm operation of the
		// API (ADR 0096); the config entry is removed here, after it ended.
		// The server's question is answered by the user here, with the lines
		// it shows (the unpushed work); -y answers yes, no terminal is no.
		// Z-INV-2 / G8: the answer is bound to what was shown.
		ask := func(op Operation) bool {
			if op.Result == nil || op.Result.Kind != ops.Rm {
				return false
			}
			return answerRemove(yes, op.Result.Lines, os.Stdin, out)
		}
		if _, err := Action("rm", name, nil, ask, func(line string) { fmt.Fprintln(out, line) }); err != nil {
			return err
		}
		c, err := loadConfig()
		if err != nil {
			return err
		}
		if err := workspace.Leave(name); err != nil {
			return err
		}
		delete(c.Workspaces, name)
		if err := c.Save(); err != nil {
			return err
		}
		fmt.Fprintf(out, "deleted workspace %s\n", name)
		return nil
	case "rename":
		if len(args) != 1 {
			return fmt.Errorf("usage: zero -w OLD workspace rename NEW")
		}
		// a rename of a workspace the server owns goes through the API (ADR 0096).
		// It returns here: this c is loaded before the rename, and saving it
		// would undo the rename.
		if flag == "" {
			return fmt.Errorf("no workspace selected; name one: zero -w OLD workspace rename NEW")
		}
		if err := RenameWorkspace(flag, args[0]); err != nil {
			return err
		}
		fmt.Fprintf(out, "renamed workspace %s to %s; its sandbox and access stay\n", flag, args[0])
		return nil
	default:
		return fmt.Errorf("usage: zero workspace [ls | create [PATH...] | inspect | add [PATH...] | drop [PATH...] | rename NEW | rm [-y]] (the workspace is -w NAME, except for ls)")
	}
	return c.Save()
}

// rmLeftover removes what a workspace that is no longer in the config left
// behind (zero ps: leftover): sandbox, token, input copy, state.
func rmLeftover(out io.Writer, c *workspace.Config, name string, yes bool) error {
	sb := leftoverID(name)
	if sb == "" {
		return fmt.Errorf("no workspace %q (zero ps lists them)", name)
	}
	for n, id := range c.IDs {
		if id == sb && c.Workspaces[n] != nil {
			return fmt.Errorf("%s is the ID of workspace %q; to remove it: zero -w %q workspace rm", sb, n, n)
		}
	}
	s := &Sandbox{Name: sb, Workspace: name, State: filepath.Join(core.StateRoot(), sb)}
	s.setGateway(stateGateway(s.State, ""))
	s.Host = s.rt().HostAlias(sb)
	// The sandbox can sit on any installed gateway; the VM gateway is last,
	// so it is also the fallback when none of them holds it.
	for _, gw := range installedGateways() {
		s.setGateway(gw)
		if s.exists() {
			break
		}
	}
	if !core.FileExists(s.State) && !core.FileExists(s.stage()) && !s.exists() {
		if err := workspace.Leave(name); err != nil {
			return err
		}
		if err := workspace.Leave(sb); err != nil {
			return err
		}
		return fmt.Errorf("no workspace %q and nothing left of one (zero ps lists them)", name)
	}
	if err := s.Rm(out, yes); err != nil {
		return err
	}
	if err := workspace.Leave(name); err != nil {
		return err
	}
	return workspace.Leave(sb)
}

// leftoverID is the ID of a workspace that is no longer in the config: by
// its old name in the mapping, as left there, or the ID itself; "" if none.
func leftoverID(arg string) string {
	if ids, err := workspace.IDs(); err == nil && ids[arg] != "" {
		return ids[arg]
	}
	if workspace.IDRe.MatchString(arg) {
		return arg
	}
	if old := "zero-" + arg; workspace.IDRe.MatchString(old) {
		return old
	}
	return ""
}

// ensureID gives workspace name its ID (ADR 0077) before a command creates
// or starts it, and first cleans up what a start under a too long old name
// left behind. created: zero itself just added name to the config.
func ensureID(c *workspace.Config, name string, created bool) error {
	names := make([]string, 0, len(c.Workspaces))
	for n := range c.Workspaces {
		names = append(names, n)
	}
	var stale string
	for range 2 {
		id, st, err := workspace.Assign(name, names, created)
		if err != nil {
			return err
		}
		if stale = st; stale == "" {
			c.IDs[name] = id
			return nil
		}
		s := &Sandbox{Name: stale, Workspace: name, State: filepath.Join(core.StateRoot(), stale)}
		s.setGateway(stateGateway(s.State, ""))
		fmt.Fprintf(os.Stderr, "workspace %s: cleaning up a start that failed under the name %s (too long for the sandbox service); it gets a new ID\n", name, stale)
		if err := s.Rm(io.Discard, true); err != nil {
			return fmt.Errorf("clean up %s: %w; then run the command again", stale, err)
		}
	}
	return fmt.Errorf("workspace %s: %s is still there after cleaning it up; remove it with zero -w %s workspace rm -y", name, stale, stale)
}

// renameWorkspace renames old to new in the config and the mapping; the ID
// and everything built from it stay (ADR 0077). It also answers a rename
// done by hand: old only in the mapping, new only in the config.
func renameWorkspace(c *workspace.Config, old, new string) error {
	if err := workspace.ValidName(new); err != nil {
		return err
	}
	inConfig, mapped := c.Workspaces[old] != nil, c.IDs[old] != ""
	switch {
	case inConfig && c.Workspaces[new] != nil:
		return fmt.Errorf("workspace %s exists", new)
	case inConfig:
		c.RenameLocal(old, new)
		c.Workspaces[new] = c.Workspaces[old]
		delete(c.Workspaces, old)
	case mapped && c.Workspaces[new] != nil && c.IDs[new] == "":
		// renamed by hand; only the mapping moves
	default:
		return fmt.Errorf("no workspace %s to rename (zero workspace ls lists them)", old)
	}
	if err := c.Save(); err != nil {
		return err
	}
	if mapped {
		if err := workspace.Rename(old, new); err != nil {
			return err
		}
	}
	return nil
}
