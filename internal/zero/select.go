package zero

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/huh/v2"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"
)

// Which workspace a command acts on (ADR 0083): -w NAME always wins and never
// asks. Without it, a directory that belongs to workspaces asks at a terminal,
// once for this command only; nothing is remembered. Without a terminal, or
// outside any workspace directory, the command stops and names -w NAME.

// selectDir is the directory a command decides by: the git repository around
// the working directory, else the working directory.
func selectDir() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if p, err := core.RealPath(cwd); err == nil {
		cwd = p
	}
	if top := gitTop(); top != "" {
		return top, nil
	}
	return cwd, nil
}

// selectWorkspace returns the workspace for this command. A flag other than
// "" is used as it is; the caller checks it exists.
func selectWorkspace(c *workspace.Config, flag, dir string, in, out *os.File) (string, error) {
	if flag != "" {
		return flag, nil
	}
	here := c.At(dir)
	if len(here) == 0 {
		return "", errors.New("no workspace here; name one with -w NAME (zero workspace list lists them)")
	}
	cur := currentWorkspace(c, here, dir)
	if !core.IsTerminal(in) || !core.IsTerminal(out) {
		// no question without a terminal; the current workspace still wins
		if cur != "" {
			return cur, nil
		}
		return "", fmt.Errorf("%s is in workspaces %s; name one with -w NAME (zero workspace list lists them)", dir, strings.Join(here, ", "))
	}
	return askWorkspace(c, here, dir, cur)
}

// currentWorkspace is the workspace the directory is: the one among here whose
// own directory list holds dir itself. "" when none or several do.
func currentWorkspace(c *workspace.Config, here []string, dir string) string {
	own := ""
	for _, n := range here {
		if slices.Contains(c.Workspaces[n].Directories, dir) {
			if own != "" {
				return ""
			}
			own = n
		}
	}
	return own
}

// askWorkspace is the one question of the directory: the matching workspaces
// with their directories; the directory's own repo is marked *. The default
// (Enter) is the current workspace, else the first one.
func askWorkspace(c *workspace.Config, here []string, dir, cur string) (string, error) {
	opts := make([]huh.Option[string], 0, len(here))
	for _, n := range here {
		opts = append(opts, huh.NewOption(n+"\n  "+workspaceDirs(c.Workspaces[n].Directories, dir), n))
	}
	value := cur
	if value == "" {
		value = here[0]
	}
	keys := huh.NewDefaultKeyMap()
	keys.Quit = key.NewBinding(key.WithKeys("ctrl+c", "esc"))
	err := huh.NewForm(huh.NewGroup(huh.NewSelect[string]().
		Title("Workspace for " + filepath.Base(dir)).
		Description(dir + " belongs to several workspaces; this command only, nothing is remembered.").
		Options(opts...).Value(&value))).WithKeyMap(keys).WithOutput(os.Stderr).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return "", errors.New("no workspace chosen; nothing done; name one with -w NAME")
	}
	return value, err
}

// workspaceDirs lists directories, the one holding dir first and marked *;
// more than four are cut to four plus "+N".
func workspaceDirs(dirs []string, dir string) string {
	var mine, others []string
	for _, d := range dirs {
		if d == dir || strings.HasPrefix(dir, d+string(filepath.Separator)) {
			mine = append(mine, "*"+filepath.Base(d))
		} else {
			others = append(others, " "+filepath.Base(d))
		}
	}
	all := append(mine, others...)
	more := ""
	if len(all) > 4 {
		more = fmt.Sprintf(" +%d", len(all)-4)
		all = all[:4]
	}
	return strings.Join(all, "  ") + more
}
