package zero

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/huh/v2"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/guidance/hostfiles"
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
		if _, _, err := resolveGuidance(w); err != nil {
			return nil, fmt.Errorf("%s: workspace %q: %w", workspace.Path(), name, err)
		}
	}
	return c, nil
}

var guidance hostfiles.Provider

func resolveGuidance(w *workspace.Workspace) (instructions, skills []string, err error) {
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

// Open returns the sandbox of the selected workspace and prints which one it
// is. With create, a missing workspace is made from the git repo around cwd.
func Open(flag string, create bool) (*Sandbox, error) {
	c, err := loadConfig()
	if err != nil {
		return nil, err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	if p, err := core.RealPath(cwd); err == nil {
		cwd = p
	}
	top := gitTop()
	changed := c.Adopt(top)
	created := false
	selectDir := top
	if selectDir == "" {
		selectDir = cwd
	}
	here := c.At(selectDir)
	remembered, err := workspace.DirectoryChoice(selectDir)
	if err != nil {
		return nil, err
	}
	if flag == "" && os.Getenv("ZERO_CONTEXT") == "" && len(here) > 1 && !slices.Contains(here, remembered) && core.IsTerminal(os.Stdin) && core.IsTerminal(os.Stderr) {
		choice, err := chooseWorkspace(c, selectDir)
		if err != nil {
			return nil, err
		}
		created = choice == newWorkspaceChoice
		if flag, err = rememberChoice(c, selectDir, choice); err != nil {
			return nil, err
		}
	}
	name, source, err := c.Resolve(flag, os.Getenv("ZERO_CONTEXT"), selectDir)
	if err != nil {
		return nil, err
	}
	if name == "" {
		if !create {
			return nil, fmt.Errorf("no workspace here; run zero up in a git repo, or use -c NAME (zero workspace lists them)")
		}
		if top == "" {
			return nil, fmt.Errorf("not inside a git repository (run zero up from a repo, or zero workspace new NAME PATH)")
		}
		name = workspace.Name(filepath.Base(top))
		if name == "" {
			return nil, fmt.Errorf("cannot derive a workspace name from %s; use zero workspace new NAME", top)
		}
		if c.Workspaces[name] != nil {
			return nil, fmt.Errorf("workspace %s exists with other directories; use zero workspace new NAME here", name)
		}
		c.Workspaces[name] = &workspace.Workspace{Directories: []string{top}}
		source, changed, created = "new", true, true
	}
	if changed {
		if err := c.Save(); err != nil {
			return nil, err
		}
	}
	if create {
		if err := ensureID(c, name, created); err != nil {
			return nil, err
		}
	}
	fmt.Fprintf(os.Stderr, "workspace: %s (%s)\n", name, source)
	s := sandboxOf(c, name)
	if s.Name == "" {
		return nil, fmt.Errorf("workspace %s has no sandbox yet; start it: zero -c %q up", name, name)
	}
	seen := map[string]string{}
	for _, f := range s.Directories {
		if _, err := os.Stat(f); err != nil {
			return nil, fmt.Errorf("directory %s is missing; restore it, or take it out of the workspace: zero -c %s workspace drop %s", f, name, f)
		}
		if other, ok := seen[filepath.Base(f)]; ok {
			return nil, fmt.Errorf("directories %s and %s have the same name; a workspace needs distinct directory names: rename one or put it in its own workspace (zero workspace new NAME PATH)", other, f)
		}
		seen[filepath.Base(f)] = f
	}
	return s, nil
}

const newWorkspaceChoice = "\x00new-workspace"

// workspaceChoices draws the one workspace question: a new standalone
// workspace, then each matching workspace and its repositories. A * names the
// repository around dir; long repository lists are shortened, and / filters.
func workspaceChoices(dir string, here []string, c *workspace.Config) (huh.Option[string], []huh.Option[string]) {
	first := huh.NewOption("new workspace: only this repo", newWorkspaceChoice)
	opts := []huh.Option[string]{first}
	for _, n := range here {
		var dirs, matching []string
		for _, d := range c.Workspaces[n].Directories {
			mark := " "
			if d == dir || strings.HasPrefix(dir, d+string(filepath.Separator)) {
				matching = append(matching, "*"+filepath.Base(d))
				continue
			}
			dirs = append(dirs, mark+filepath.Base(d))
		}
		dirs = append(matching, dirs...)
		more := ""
		if len(dirs) > 4 {
			more = fmt.Sprintf(" +%d", len(dirs)-4)
			dirs = dirs[:4]
		}
		opts = append(opts, huh.NewOption(n+"\n  "+strings.Join(dirs, "  ")+more, n))
	}
	return first, opts
}

// standaloneName derives a free name for a workspace made by the question.
func standaloneName(c *workspace.Config, dir string) (string, error) {
	base := workspace.Name(filepath.Base(dir))
	if base == "" {
		return "", fmt.Errorf("cannot derive a workspace name from %s; use zero workspace new NAME", dir)
	}
	for i := 2; ; i++ {
		if c.Workspaces[base] == nil {
			return base, nil
		}
		base = workspace.Name(fmt.Sprintf("%s-%d", filepath.Base(dir), i))
	}
}

func chooseWorkspace(c *workspace.Config, dir string) (string, error) {
	here := c.At(dir)
	if len(here) == 0 {
		return "", fmt.Errorf("this directory is in no workspace; use zero -c NAME …")
	}
	choice, opts := workspaceChoices(dir, here, c)
	value := choice.Value
	if remembered, err := workspace.DirectoryChoice(dir); err != nil {
		return "", err
	} else if slices.Contains(here, remembered) {
		value = remembered
	}
	keys := huh.NewDefaultKeyMap()
	keys.Quit = key.NewBinding(key.WithKeys("ctrl+c", "esc"))
	err := huh.NewForm(huh.NewGroup(huh.NewSelect[string]().
		Title("Workspace for " + filepath.Base(dir)).
		Description(dir + ": / filters; Esc: nothing is done.").
		Options(opts...).Value(&value))).WithKeyMap(keys).WithOutput(os.Stderr).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return "", errors.New("no workspace chosen; nothing done; name one: zero -c NAME …")
	}
	return value, err
}

// rememberChoice adds the config entry and persists the answer to the
// question, returning the selected name. The config is saved first so a
// newly created standalone workspace never exists only in remembered state.
func rememberChoice(c *workspace.Config, dir, name string) (string, error) {
	created := false
	if name == newWorkspaceChoice {
		var err error
		if name, err = standaloneName(c, dir); err != nil {
			return "", err
		}
		c.Workspaces[name] = &workspace.Workspace{Directories: []string{dir}}
		created = true
	}
	if !slices.Contains(c.At(dir), name) {
		return "", fmt.Errorf("workspace %q does not hold this directory; use zero -c NAME …", name)
	}
	if err := c.Save(); err != nil {
		if created {
			delete(c.Workspaces, name)
		}
		return "", err
	}
	if err := workspace.RememberDirectory(dir, name); err != nil {
		return "", err
	}
	return name, nil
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
		Name:         id,
		Workspace:    name,
		Directories:  c.Workspaces[name].Directories,
		Tools:        tools,
		Caps:         c.Workspaces[name].Policy.Capabilities,
		Allow:        c.Workspaces[name].Policy.Network.Allow,
		Instructions: instr,
		Skills:       skills,
		Models:       c.Workspaces[name].Models,
		Model:        c.Workspaces[name].Model,
		Runtime:      c.Workspaces[name].Runtime,
		Providers:    c.Providers,
		ProviderKeys: c.ProviderKeys,
		Repo:         repo,
		Top:          top,
		Dir:          dir,
		State:        state,
	}
	s.setGateway(stateGateway(s.State, s.Runtime))
	s.Host = s.rt().HostAlias(s.Name)
	return s
}

// sandboxDir is where a host directory lives inside the sandbox.
func sandboxDir(top string) string {
	if isInput(top) {
		return inputMount + "/" + filepath.Base(top)
	}
	return "/tmp/zero/" + filepath.Base(top)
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
	if name == "" {
		return fmt.Errorf("usage: zero workspace new NAME [PATH...]")
	}
	if err := workspace.ValidName(name); err != nil {
		return err
	}
	if ws[name] != nil {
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
	cwd, _ := os.Getwd()
	if p, err := core.RealPath(cwd); err == nil {
		cwd = p
	}
	if top := gitTop(); top != "" {
		cwd = top
	}
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "", "list":
		names := make([]string, 0, len(c.Workspaces))
		for n := range c.Workspaces {
			names = append(names, n)
		}
		sort.Strings(names)
		here := c.At(cwd)
		choice, err := workspace.DirectoryChoice(cwd)
		if err != nil {
			return err
		}
		for _, n := range names {
			mark := " "
			if n == choice && slices.Contains(here, n) {
				mark = "*"
			} else if slices.Contains(here, n) {
				mark = "+"
			}
			fmt.Fprintf(out, "%s %-20s %s\n", mark, n, strings.Join(c.Workspaces[n].Directories, " "))
		}
		fmt.Fprintln(os.Stderr, "legend: * remembered workspace, + workspace of this directory")
		return nil
	case "--prompt":
		if name, _, err := c.Resolve(flag, os.Getenv("ZERO_CONTEXT"), cwd); err == nil {
			fmt.Fprintln(out, name)
		}
		return nil
	case "new":
		if len(args) == 0 {
			return newNameErr(c.Workspaces, "")
		}
		if err := newNameErr(c.Workspaces, args[0]); err != nil {
			return err
		}
		ps, err := paths(args[1:])
		if err != nil {
			return err
		}
		c.Workspaces[args[0]] = &workspace.Workspace{Directories: ps}
		if err := ensureID(c, args[0], true); err != nil {
			return err
		}
	case "add", "drop":
		name, _, err := c.Resolve(flag, os.Getenv("ZERO_CONTEXT"), cwd)
		if err != nil {
			return err
		}
		if name == "" {
			return fmt.Errorf("no workspace selected; name one: zero -c NAME workspace %s [PATH...] (zero ls lists them)", sub)
		}
		w := c.Workspaces[name]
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
				return fmt.Errorf("%s is not in workspace %s (directories: %s); name one of them: zero -c %s workspace drop PATH", p, name, strings.Join(w.Directories, " "), name)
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
			return fmt.Errorf("a workspace needs at least one directory; to delete the workspace: zero workspace rm %s", name)
		}
		fmt.Fprintf(out, "%s: %s\n", name, strings.Join(w.Directories, " "))
	case "rm":
		yes := slices.Contains(args, "-y")
		args = slices.DeleteFunc(args, func(a string) bool { return a == "-y" })
		if len(args) != 1 {
			return fmt.Errorf("usage: zero workspace rm [-y] NAME (zero workspace lists them)")
		}
		if c.Workspaces[args[0]] == nil {
			return rmLeftover(out, c, args[0], yes)
		}
		if c.IDs[args[0]] == "" {
			delete(c.Workspaces, args[0])
			fmt.Fprintf(out, "deleted workspace %s\n", args[0])
			return c.Save()
		}
		s := sandboxOf(c, args[0])
		if err := s.Rm(out, yes); err != nil {
			return err
		}
		if err := workspace.Forget(args[0]); err != nil {
			return err
		}
		delete(c.Workspaces, args[0])
		fmt.Fprintf(out, "deleted workspace %s\n", args[0])
	case "rename":
		if len(args) != 2 {
			return fmt.Errorf("usage: zero workspace rename OLD NEW")
		}
		if err := renameWorkspace(c, args[0], args[1]); err != nil {
			return err
		}
		fmt.Fprintf(out, "renamed workspace %s to %s; its sandbox and access stay\n", args[0], args[1])
	default:
		return fmt.Errorf("usage: zero workspace [new NAME [PATH...] | add [PATH...] | drop [PATH...] | rename OLD NEW | rm [-y] NAME | --prompt]")
	}
	return c.Save()
}

// rmLeftover removes what a workspace that is no longer in the config left
// behind (zero ls: leftover): sandbox, token, input copy, state.
func rmLeftover(out io.Writer, c *workspace.Config, name string, yes bool) error {
	sb := leftoverID(name)
	if sb == "" {
		return fmt.Errorf("no workspace %q (zero ls lists them)", name)
	}
	for n, id := range c.IDs {
		if id == sb && c.Workspaces[n] != nil {
			return fmt.Errorf("%s is the ID of workspace %q; to remove it: zero workspace rm %q", sb, n, n)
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
		if err := workspace.Forget(name); err != nil {
			return err
		}
		if err := workspace.Forget(sb); err != nil {
			return err
		}
		return fmt.Errorf("no workspace %q and nothing left of one (zero ls lists them)", name)
	}
	if err := s.Rm(out, yes); err != nil {
		return err
	}
	if err := workspace.Forget(name); err != nil {
		return err
	}
	return workspace.Forget(sb)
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
		id, st, err := workspace.Ensure(name, names, created)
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
	return fmt.Errorf("workspace %s: %s is still there after cleaning it up; remove it with zero workspace rm -y %s", name, stale, stale)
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
		c.Workspaces[new] = c.Workspaces[old]
		delete(c.Workspaces, old)
	case mapped && c.Workspaces[new] != nil && c.IDs[new] == "":
		// renamed by hand; only the mapping moves
	default:
		return fmt.Errorf("no workspace %s to rename (zero workspace lists them)", old)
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
