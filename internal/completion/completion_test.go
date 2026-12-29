package completion

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// fixture points the install directories at a temp dir.
func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	Dirs = map[string]string{
		"bash": filepath.Join(dir, "bash"),
		"zsh":  filepath.Join(dir, "zsh"),
		"fish": filepath.Join(dir, "fish"),
	}
	return dir
}

func root() *cobra.Command {
	r := &cobra.Command{Use: "zero"}
	r.AddCommand(&cobra.Command{Use: "ps"}, &cobra.Command{Use: "workspace"})
	return r
}

// TestInstallWritesAllThreeAndRemoveDeletesThem: install and uninstall
// (ADR 0097) act on bash, zsh and fish, and a second remove is not an error.
func TestInstallWritesAllThreeAndRemoveDeletesThem(t *testing.T) {
	fixture(t)
	var out bytes.Buffer
	if err := Install(root(), &out); err != nil {
		t.Fatal(err)
	}
	for _, tg := range Targets() {
		b, err := os.ReadFile(tg.File)
		if err != nil {
			t.Fatalf("%s: %v", tg.Shell, err)
		}
		// the scripts ask the zero binary for the candidates (cobra __complete)
		if !strings.Contains(string(b), "__complete") {
			t.Errorf("%s script does not call zero __complete", tg.Shell)
		}
	}
	if err := Remove(&out, true); err != nil {
		t.Fatal(err)
	}
	for _, tg := range Targets() {
		if _, err := os.Stat(tg.File); !os.IsNotExist(err) {
			t.Errorf("%s still installed: %v", tg.Shell, err)
		}
	}
	if err := Remove(&out, true); err != nil {
		t.Errorf("second remove: %v", err)
	}
}

// TestRemoveWithoutRootLeavesSystemFiles: only root touches the system's files.
func TestRemoveWithoutRootLeavesSystemFiles(t *testing.T) {
	fixture(t)
	var out bytes.Buffer
	if err := Install(root(), &out); err != nil {
		t.Fatal(err)
	}
	if err := Remove(&out, false); err != nil {
		t.Fatal(err)
	}
	for _, tg := range Targets() {
		if _, err := os.Stat(tg.File); err != nil {
			t.Errorf("%s removed without root: %v", tg.Shell, err)
		}
	}
}

func TestScriptRejectsUnknownShell(t *testing.T) {
	if err := Script(root(), "tcsh", &bytes.Buffer{}); err == nil {
		t.Error("tcsh has no script")
	}
}

// Install refuses a target that is a symlink: writing through it would change
// a file the link points at, possibly outside the completion directory.
func TestInstallRefusesSymlinkTarget(t *testing.T) {
	dir := fixture(t)
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(Dirs["bash"], 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(Dirs["bash"], "zero")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Install(root(), &out); err == nil {
		t.Fatal("a symlink target was written")
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("the symlink target was changed: %q", b)
	}
}

// Install refuses a target that is a directory or another non-regular file.
func TestInstallRefusesNonRegularTarget(t *testing.T) {
	fixture(t)
	if err := os.MkdirAll(filepath.Join(Dirs["zsh"], "_zero"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Install(root(), &out); err == nil {
		t.Fatal("a directory target was replaced")
	}
}

// Remove refuses to delete a symlink or directory at a target: it removes only
// a regular script (as root, at uninstall).
func TestRemoveRefusesNonRegularTarget(t *testing.T) {
	dir := fixture(t)
	victim := filepath.Join(dir, "victim")
	os.WriteFile(victim, []byte("keep"), 0o644)
	if err := os.MkdirAll(Dirs["fish"], 0o755); err != nil {
		t.Fatal(err)
	}
	os.Symlink(victim, filepath.Join(Dirs["fish"], "zero.fish"))
	var out bytes.Buffer
	if err := Remove(&out, true); err == nil {
		t.Fatal("a symlink was removed")
	}
	if _, err := os.Stat(victim); err != nil {
		t.Errorf("the symlink target was removed: %v", err)
	}
}
