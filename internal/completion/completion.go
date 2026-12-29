// Package completion writes the shell completion scripts of zero to the
// system's directories (FHS, the places bash-completion, zsh and fish read
// from), and removes them again. `sudo zero install` writes them and
// `sudo zero uninstall` removes them (ADR 0097).
package completion

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// Target is one shell and the file its completion script lives in.
type Target struct {
	Shell string // bash, zsh or fish
	File  string // the system path
}

// Dirs are where the scripts go. Variables so the tests can use a temp dir.
var Dirs = map[string]string{
	"bash": "/usr/share/bash-completion/completions",
	"zsh":  "/usr/share/zsh/site-functions",
	"fish": "/usr/share/fish/vendor_completions.d",
}

// Targets are the three scripts, in the order install writes them.
func Targets() []Target {
	return []Target{
		{"bash", filepath.Join(Dirs["bash"], "zero")},
		{"zsh", filepath.Join(Dirs["zsh"], "_zero")},
		{"fish", filepath.Join(Dirs["fish"], "zero.fish")},
	}
}

// Script writes the completion script of shell from root.
func Script(root *cobra.Command, shell string, w io.Writer) error {
	switch shell {
	case "bash":
		return root.GenBashCompletionV2(w, true)
	case "zsh":
		return root.GenZshCompletion(w)
	case "fish":
		return root.GenFishCompletion(w, true)
	}
	return fmt.Errorf("no completion for %q; use bash, zsh or fish", shell)
}

// Install writes the three scripts. The file is replaced at once; a directory
// that does not exist yet is made (a shell that is not installed gets a file
// nobody reads, which is harmless). It needs root: the files belong to the system.
func Install(root *cobra.Command, out io.Writer) error {
	for _, t := range Targets() {
		var b bytes.Buffer
		if err := Script(root, t.Shell, &b); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(t.File), 0o755); err != nil {
			return fmt.Errorf("zero install: completion for %s: %w", t.Shell, err)
		}
		if err := checkTarget(t.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("zero install: completion for %s: %w", t.Shell, err)
		}
		if err := os.WriteFile(t.File, b.Bytes(), 0o644); err != nil {
			return fmt.Errorf("zero install: completion for %s: %w", t.Shell, err)
		}
		fmt.Fprintf(out, "installed %s completion: %s\n", t.Shell, t.File)
	}
	return nil
}

// Remove deletes the three scripts; a missing one is not an error. Without
// root the system's files are left alone: only sudo zero uninstall removes them.
func Remove(out io.Writer, root bool) error {
	if !root {
		return nil
	}
	for _, t := range Targets() {
		if err := checkTarget(t.File); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return fmt.Errorf("zero uninstall: completion for %s: %w", t.Shell, err)
		}
		err := os.Remove(t.File)
		switch {
		case err == nil:
			fmt.Fprintf(out, "removed %s completion: %s\n", t.Shell, t.File)
		case errors.Is(err, fs.ErrNotExist):
		default:
			return fmt.Errorf("zero uninstall: remove %s completion: %w", t.Shell, err)
		}
	}
	return nil
}

// checkTarget refuses a completion path that is not a regular file or is
// missing: a symlink or directory there would be written through or removed
// as a whole, outside the completion directory. A missing file is fine
// (fs.ErrNotExist); install then creates it.
func checkTarget(path string) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file (%s); remove it by hand, zero does not follow links or replace directories", path, fi.Mode().Type())
	}
	return nil
}
