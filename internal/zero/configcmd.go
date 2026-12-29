package zero

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/teamconfig"
	"github.com/Breee/z3r0/internal/workspace"
	"go.yaml.in/yaml/v3"
)

// ConfigCommand is `zero config VERB ...` (#404). ws is the workspace the
// command acts on (-w, or the one here); global is --global. Reads print the
// config; a change goes to the team config as a merge request, or to
// local.yaml at once for a machine-local workspace (ADR 0089).
func ConfigCommand(out io.Writer, ws string, global bool, verb string, args []string) error {
	switch verb {
	case "list":
		return configList(out, ws, global, args)
	case "get":
		if len(args) != 1 {
			return fmt.Errorf("usage: zero config get KEY")
		}
		k, err := checkKey(args[0], global, ws)
		if err != nil {
			return err
		}
		return configGet(out, ws, k)
	case "set":
		if len(args) < 2 {
			return fmt.Errorf("usage: zero config set KEY VALUE...")
		}
		return configSet(out, ws, global, "set", args[0], args[1:])
	case "add", "remove":
		if len(args) < 2 {
			return fmt.Errorf("usage: zero config %s KEY VALUE...", verb)
		}
		return configSet(out, ws, global, verb, args[0], args[1:])
	case "unset":
		if len(args) != 1 {
			return fmt.Errorf("usage: zero config unset KEY")
		}
		return configUnset(out, ws, global, args[0])
	case "edit":
		return configEdit(out, ws, global)
	}
	return fmt.Errorf("zero config: unknown verb %q; one of: list, get, set, unset, add, remove, edit", verb)
}

// settingAt reads the value of k in the config file: its list or its single
// value, as the file holds it; nil when the key is not set.
func settingAt(k setting, ws string) (*yaml.Node, error) {
	file, at, _ := keyFile(k, ws)
	return teamconfig.Value(file, keyPath(k, at))
}

// configGet prints one key's value: one line per list item, or the value.
func configGet(out io.Writer, ws string, k setting) error {
	n, err := settingAt(k, ws)
	if err != nil {
		return err
	}
	if n == nil {
		return nil
	}
	if n.Kind == yaml.SequenceNode {
		for _, c := range n.Content {
			fmt.Fprintln(out, c.Value)
		}
		return nil
	}
	fmt.Fprintln(out, n.Value)
	return nil
}

// configList prints every key of the workspace (or every global key) and its
// value; -o json|yaml prints the same as a map.
func configList(out io.Writer, ws string, global bool, args []string) error {
	format := ""
	for i, a := range args {
		if a == "-o" || a == "--output" {
			if i+1 < len(args) {
				format = args[i+1]
			}
		}
	}
	m := map[string]any{}
	for _, k := range settings {
		if (k.level == levelGlobal) != global {
			continue
		}
		if !global && ws == "" {
			return fmt.Errorf("name the workspace: zero -w NAME config list, or zero config list --global")
		}
		n, err := settingAt(k, ws)
		if err != nil {
			return err
		}
		if n == nil {
			continue
		}
		var v any
		if err := n.Decode(&v); err != nil {
			return err
		}
		m[k.name] = v
	}
	if global {
		if err := providerKeysInto(m); err != nil {
			return err
		}
	}
	if format != "" {
		return Format(out, format, m)
	}
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		fmt.Fprintf(out, "%-18s %s\n", n, strings.Join(listValues(m[n]), " "))
	}
	return nil
}

// providerKeysInto adds each provider_keys.<provider> the file holds to m.
func providerKeysInto(m map[string]any) error {
	n, err := teamconfig.Value(workspace.Path(), []string{"provider_keys"})
	if err != nil || n == nil || n.Kind != yaml.MappingNode {
		return err
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		m[providerKeyPrefix+n.Content[i].Value] = n.Content[i+1].Value
	}
	return nil
}

// listValues is a value as words for the plain list.
func listValues(v any) []string {
	if l, ok := v.([]any); ok {
		out := make([]string, 0, len(l))
		for _, x := range l {
			out = append(out, fmt.Sprint(x))
		}
		return out
	}
	return []string{fmt.Sprint(v)}
}

// configSet sets a value or list; with remove, it takes values out of a list;
// add appends. The list kinds are the ones add and remove take.
func configSet(out io.Writer, ws string, global bool, verb, name string, values []string) error {
	k, err := checkKey(name, global, ws)
	if err != nil {
		return err
	}
	remove := verb == "remove"
	if !k.list {
		switch {
		case remove:
			return fmt.Errorf("%s is a single value: use zero config unset %s", k.name, k.name)
		case verb == "add":
			return fmt.Errorf("%s is a single value: use zero config set %s VALUE", k.name, k.name)
		case len(values) > 1:
			return fmt.Errorf("%s is a single value; give one VALUE", k.name)
		}
	}
	if err := checkValue(k, values); err != nil {
		return err
	}
	edit := func(file string, at []string) error {
		if !k.list {
			return teamconfig.Set(file, keyPath(k, at), scalar(values[0]))
		}
		cur, err := teamconfig.Value(file, keyPath(k, at))
		if err != nil {
			return err
		}
		next := []string{}
		if cur != nil && cur.Kind == yaml.SequenceNode {
			for _, c := range cur.Content {
				next = append(next, c.Value)
			}
		}
		if remove {
			next = slices.DeleteFunc(next, func(v string) bool { return slices.Contains(values, v) })
		} else {
			for _, v := range values {
				if !slices.Contains(next, v) {
					next = append(next, v)
				}
			}
		}
		return teamconfig.SetList(file, keyPath(k, at), next)
	}
	return change(out, ws, k, global, fmt.Sprintf("zero: %s %s of %s", verb, k.name, target(ws, global)), edit)
}

// configUnset removes a key: a single value or a whole list.
func configUnset(out io.Writer, ws string, global bool, name string) error {
	k, err := checkKey(name, global, ws)
	if err != nil {
		return err
	}
	edit := func(file string, at []string) error {
		return teamconfig.Unset(file, keyPath(k, at))
	}
	return change(out, ws, k, global, fmt.Sprintf("zero: unset %s of %s", k.name, target(ws, global)), edit)
}

// configEdit opens the file of the scope in $EDITOR. The edited file is kept
// only when it loads: for a machine-local workspace it is written at once, for
// a team change it goes to the team config as a merge request. The editor runs
// on a copy, so a refused edit leaves the real file as it was.
func configEdit(out io.Writer, ws string, global bool) error {
	file := workspace.Path()
	k := setting{name: "edit", level: levelGlobal}
	if !global {
		if ws == "" {
			return fmt.Errorf("name the workspace: zero -w NAME config edit, or zero config edit --global")
		}
		k.level = levelWorkspace
		file, _, _ = keyFile(k, ws)
	}
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		return fmt.Errorf("no editor: set EDITOR, for example EDITOR=vi zero config edit")
	}
	before, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(file), filepath.Base(file)+".edit-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(before); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	cmd := exec.Command("sh", "-c", editor+" \"$1\"", "zero-edit", tmp.Name())
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("editor: %w", err)
	}
	after, err := os.ReadFile(tmp.Name())
	if err != nil {
		return err
	}
	if bytes.Equal(before, after) {
		fmt.Fprintln(out, "no change")
		return nil
	}
	edit := func(f string, _ []string) error {
		return os.WriteFile(f, after, 0o600)
	}
	return change(out, ws, k, global, fmt.Sprintf("zero: edit config of %s", target(ws, global)), edit)
}

// change applies one edit: edit(file, at) changes the key's file. A global key
// or a team workspace goes to the team config as a merge request; a
// machine-local workspace is written at once, and rolled back when the config
// no longer loads.
func change(out io.Writer, ws string, k setting, global bool, title string, edit func(file string, at []string) error) error {
	file, at, local := keyFile(k, ws)
	if local && !global {
		before, err := os.ReadFile(file)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := edit(file, at); err != nil {
			return err
		}
		if _, err := workspace.Load(); err != nil {
			if before == nil {
				os.Remove(file)
			} else {
				os.WriteFile(file, before, 0o600)
			}
			return fmt.Errorf("%w\nzero: config not changed", err)
		}
		fmt.Fprintf(out, "changed %s (machine-local, %s); takes effect at the next zero up\n", target(ws, global), file)
		return nil
	}
	return teamChange(out, title, k, ws, global, edit)
}

// teamChange sends a change of the team config as a merge request (ADR 0089).
func teamChange(out io.Writer, title string, k setting, ws string, global bool, edit func(file string, at []string) error) error {
	remote, err := originURL(teamconfig.Dir())
	if err != nil {
		return fmt.Errorf("the team config %s has no origin; add a GitLab remote first: git -C %s remote add origin <url>", teamconfig.Dir(), teamconfig.Dir())
	}
	host, _, ok := gitlab.ParseRemote(remote)
	if !ok {
		return fmt.Errorf("the origin of %s is not a repo URL zero can read; zero supports GitLab only (ADR 0089)", teamconfig.Dir())
	}
	forge := gitlab.Forge{HostName: host}
	if err := forge.LoggedIn(); err != nil {
		return fmt.Errorf("%w; the merge request needs a login to %s", err, host)
	}
	branch := teamconfig.Branch(teamconfig.User(), time.Now())
	url, err := teamconfig.Run(teamconfig.Change{
		Dir:    teamconfig.Dir(),
		Branch: branch,
		Title:  title,
		Edit: func() error {
			file, at, _ := keyFile(k, ws)
			return edit(file, at)
		},
		Validate: func() error {
			_, err := workspace.Load()
			return err
		},
		OpenMR: func(b, t, body string) (string, error) {
			return forge.OpenMR(teamconfig.Dir(), b, t, body)
		},
	})
	if url != "" {
		fmt.Fprintf(out, "merge request: %s\nnot live for the team until it is merged.\n", url)
	}
	return err
}

// originURL is the configured URL of the team config's origin (not the one
// git rewrites with insteadOf), so the forge reads the host it is set to.
func originURL(dir string) (string, error) {
	return core.Sh("git", "-C", dir, "config", "--get", "remote.origin.url")
}

// target names the scope of a change for titles and messages.
func target(ws string, global bool) string {
	if global {
		return "the global config"
	}
	return "workspace " + ws
}

// scalar is a single YAML string value.
func scalar(v string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v}
}

// ConfigWorkspace is the workspace a config verb acts on without -w (#404,
// the design's multi-workspace rule). A directory in one workspace is that
// workspace. In several: at a terminal zero asks (this command only); without
// one a write is refused, naming -w, and a read uses the workspace the
// directory is in, printing which one it used.
func ConfigWorkspace(write bool) (string, error) {
	c, err := loadConfig()
	if err != nil {
		return "", err
	}
	dir, err := selectDir()
	if err != nil {
		return "", err
	}
	here := c.At(dir)
	switch {
	case len(here) == 0:
		return "", errors.New("no workspace here; name one with -w NAME (zero workspace ls lists them)")
	case len(here) == 1:
		return here[0], nil
	}
	if core.IsTerminal(os.Stdin) && core.IsTerminal(os.Stdout) {
		return askWorkspace(c, here, dir, currentWorkspace(c, here, dir))
	}
	if write {
		return "", fmt.Errorf("%s is in workspaces %s; name one with -w NAME, for example zero -w %s config set ...", dir, strings.Join(here, ", "), here[0])
	}
	cur := currentWorkspace(c, here, dir)
	if cur == "" {
		return "", fmt.Errorf("%s is in workspaces %s; name one with -w NAME (zero workspace ls lists them)", dir, strings.Join(here, ", "))
	}
	fmt.Fprintf(os.Stderr, "workspace: %s\n", cur)
	return cur, nil
}
