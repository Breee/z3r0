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
func ConfigCommand(out io.Writer, ws string, global, personal bool, verb string, args []string) error {
	if personal && verb != "edit" {
		return fmt.Errorf("--personal is for edit only; provider_keys is set with zero config set --global provider_keys.<name> COMMAND (kept in your local file)")
	}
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
		return configEdit(out, ws, global, personal)
	case "check":
		if len(args) != 0 {
			return fmt.Errorf("usage: zero config check")
		}
		if _, err := loadConfig(); err != nil {
			return err
		}
		fmt.Fprintln(out, "config ok")
		return nil
	}
	return fmt.Errorf("zero config: unknown verb %q; one of: list, get, set, unset, add, remove, edit, check", verb)
}

// settingAt reads the value of k in the config file: its list or its single
// value, as the file holds it; nil when the key is not set.
func settingAt(k setting, ws string) (*yaml.Node, error) {
	file, at, _ := keyFile(k, ws)
	return teamconfig.Value(file, keyPath(k, at))
}

// configGet prints one key's value: one line per list item, or the value.
func configGet(out io.Writer, ws string, k setting) error {
	if isProviderKey(k.name) || isMCPToken(k.name) {
		return fmt.Errorf("%s holds a command that runs on this machine; zero does not print it. Set it with zero config set --global %s COMMAND", k.name, k.name)
	}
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
	if global {
		// A refused team block (provider_keys, mcp_tokens) is reported here,
		// not silently skipped: the refusal says what to move (#430, #442).
		if _, err := workspace.Load(); err != nil {
			return err
		}
	}
	m := map[string]any{}
	for _, k := range settings {
		if (k.level == levelGlobal) != global || isPersonalKey(k.name) {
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
		if err := mcpTokensInto(m); err != nil {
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

// providerKeysInto lists which providers have a key command, never the command:
// the value is "set" (ADR 0056).
func providerKeysInto(m map[string]any) error {
	n, err := teamconfig.Value(workspace.LocalPath(), []string{"provider_keys"})
	if err != nil || n == nil || n.Kind != yaml.MappingNode {
		return err
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		m[providerKeyPrefix+n.Content[i].Value] = "set"
	}
	return nil
}

// mcpTokensInto lists which MCP servers have a token command, never the
// command: the value is "set" (ADR 0099).
func mcpTokensInto(m map[string]any) error {
	n, err := teamconfig.Value(workspace.LocalPath(), []string{"mcp_tokens"})
	if err != nil || n == nil || n.Kind != yaml.MappingNode {
		return err
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		m[mcpTokenPrefix+n.Content[i].Value] = "set"
	}
	return nil
}

// isProviderKey is a global key provider_keys.<provider>.
func isProviderKey(name string) bool {
	return strings.HasPrefix(name, providerKeyPrefix)
}

// isPersonalKey is a global key that is kept in the personal file (local.yaml)
// even with --global: provider and MCP commands, and the LiteLLM endpoint (ADR
// 0105). It is never written to the team config.
func isPersonalKey(name string) bool {
	return name == "litellm" || isProviderKey(name) || isMCPToken(name)
}

// isMCPToken is a global key mcp_tokens.<server>: a command, never printed.
func isMCPToken(name string) bool {
	return strings.HasPrefix(name, mcpTokenPrefix)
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
	if isProviderKey(k.name) || isMCPToken(k.name) {
		if verb != "set" {
			return fmt.Errorf("%s is a single value: use zero config set %s COMMAND", k.name, k.name)
		}
		if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
			return fmt.Errorf("%s needs one COMMAND that prints the token, for example: zero config set --global %s \"pass show NAME\"", k.name, k.name)
		}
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
	if k.name == "provider_keys" {
		return fmt.Errorf("provider_keys: unset one provider, for example zero config unset --global provider_keys.openai")
	}
	edit := func(file string, at []string) error {
		return teamconfig.Unset(file, keyPath(k, at))
	}
	return change(out, ws, k, global, fmt.Sprintf("zero: unset %s of %s", k.name, target(ws, global)), edit)
}

// configEdit opens one file in $EDITOR, on a copy. The file is chosen by the
// scope, never by the caller's guess: a workspace's file (its own drop-in, its
// machine-local file, or the team config); --global is the team config, where
// the global settings are; --personal is local.yaml, the file for personal
// settings such as provider_keys. The edited copy replaces the file only when
// the config loads; a team file goes to the team config as a merge request.
func configEdit(out io.Writer, ws string, global, personal bool) error {
	if personal && (global || ws != "") {
		return fmt.Errorf("--personal is its own scope: zero config edit --personal")
	}
	k := setting{name: "edit", level: levelGlobal}
	var file string
	switch {
	case personal:
		file = workspace.LocalPath()
	case global:
		file = workspace.Path()
	default:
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
	// the copy lives outside the file's directory: a team repo must stay clean
	tmp, err := os.CreateTemp("", "zero-edit-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(before); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	cmd := exec.Command("sh", "-c", editor+` "$1"`, "zero-edit", tmp.Name())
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
	if personal {
		// the personal file is not a team change: check it, then keep it
		if err := checkCopy(file, after); err != nil {
			return err
		}
		fmt.Fprintf(out, "changed personal settings (%s); never in the team config\n", file)
		return nil
	}
	if global || !isLocalWorkspace(ws) {
		// the team config: the edit is the whole file, sent as a merge request
		return teamChange(out, "zero: edit the team config", k, ws, true, func(f string, _ []string) error {
			if f != file {
				return fmt.Errorf("edit: %s is not the team config", f)
			}
			return workspace.WriteAtomic(f, after)
		})
	}
	if err := checkCopy(file, after); err != nil {
		return err
	}
	fmt.Fprintf(out, "changed workspace %s (machine-local, %s); takes effect at the next zero up\n", ws, file)
	return nil
}

// isLocalWorkspace reports whether ws lives in the machine-local file.
func isLocalWorkspace(ws string) bool {
	return workspace.IsLocalFile(ws)
}

// checkCopy validates an edit before it is kept. The content is written over
// file, the whole config is loaded, and the old bytes come back when it does
// not load (the file then holds exactly what it held before). On success the
// content stays in file.
func checkCopy(file string, content []byte) error {
	before, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := workspace.WriteAtomic(file, content); err != nil {
		return err
	}
	if _, err := loadConfig(); err != nil {
		if rerr := restore(file, before); rerr != nil {
			return fmt.Errorf("%w\nzero: config is NOT restored and may be invalid: %v; fix %s by hand", err, rerr, file)
		}
		return fmt.Errorf("%w\nzero: config not changed", err)
	}
	return nil
}

// change applies one edit: edit(file, at) changes the key's file. A global
// key is personal (local.yaml) for provider_keys and team config otherwise; a
// machine-local workspace is written at once; a team change goes to the team
// config as a merge request (ADR 0089). Every write is validated first and
// rolled back when the config no longer loads.
func change(out io.Writer, ws string, k setting, global bool, title string, edit func(file string, at []string) error) error {
	if k.name == "provider_keys" || isPersonalKey(k.name) {
		return personalChange(out, k, title, edit)
	}
	file, at, local := keyFile(k, ws)
	if local && !global {
		return localChange(out, ws, k, file, at, edit)
	}
	return teamChange(out, title, k, ws, global, edit)
}

// localChange writes a machine-local change at once and rolls back when the
// config does not load. A rollback that fails is reported as such.
func localChange(out io.Writer, ws string, k setting, file string, at []string, edit func(file string, at []string) error) error {
	return writeLocal(out, ws, file, at, edit, "machine-local")
}

// writeLocal applies edit to file, validates the whole config and rolls back
// when it does not load. scope names the file in the message.
func writeLocal(out io.Writer, ws, file string, at []string, edit func(file string, at []string) error, scope string) error {
	before, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := edit(file, at); err != nil {
		return err
	}
	if _, err := loadConfig(); err != nil {
		if rerr := restore(file, before); rerr != nil {
			return fmt.Errorf("%w\nzero: config is NOT restored and may be invalid: %v; fix %s by hand", err, rerr, file)
		}
		return fmt.Errorf("%w\nzero: config not changed", err)
	}
	fmt.Fprintf(out, "changed %s (%s, %s); takes effect at the next zero up\n", target(ws, false), scope, file)
	return nil
}

// personalChange writes provider_keys to local.yaml, never to the team repo,
// so no team change can add a command that runs on this machine (#404).
func personalChange(out io.Writer, k setting, title string, edit func(file string, at []string) error) error {
	file := workspace.LocalPath()
	before, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := edit(file, nil); err != nil {
		return err
	}
	if _, err := loadConfig(); err != nil {
		if rerr := restore(file, before); rerr != nil {
			return fmt.Errorf("%w\nzero: config is NOT restored and may be invalid: %v; fix %s by hand", err, rerr, file)
		}
		return fmt.Errorf("%w\nzero: config not changed", err)
	}
	fmt.Fprintf(out, "changed %s (personal, %s; never in the team config)\n", k.name, file)
	return nil
}

// restore puts back the bytes a file had before a refused change; a file that
// did not exist is removed. It returns the error instead of hiding it.
func restore(file string, before []byte) error {
	if before == nil {
		return os.Remove(file)
	}
	return workspace.WriteAtomic(file, before)
}

// teamChange sends a change of the team config as a merge request (ADR 0089).
func teamChange(out io.Writer, title string, k setting, ws string, global bool, edit func(file string, at []string) error) error {
	remote, err := originURL(teamconfig.Dir())
	if err != nil {
		// No origin: the team config is local only (ADR 0089), so there is no
		// merge request to open. The change is written here, validated first.
		file, at, _ := keyFile(k, ws)
		return writeLocal(out, ws, file, at, edit, "team config without origin, local only")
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
			_, err := loadConfig()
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
