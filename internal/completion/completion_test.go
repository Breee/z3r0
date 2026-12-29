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
