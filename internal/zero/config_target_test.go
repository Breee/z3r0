package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// setupConfig points zero's config and state at fresh dirs and writes
// local.yaml (machine-local workspaces) and config.yaml (team) when given.
func setupConfig(t *testing.T, team, local string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(workspace.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(workspace.LocalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	// litellm is personal (ADR 0105): a team file that names it is refused, so
	// the line moves to the machine-local file.
	if line := "litellm: https://llm.example.com\n"; strings.Contains(team, line) {
		team = strings.Replace(team, line, "", 1)
		local = line + local
	}
	if team != "" {
		if err := os.WriteFile(workspace.Path(), []byte(team), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if local != "" {
		if err := os.WriteFile(workspace.LocalPath(), []byte(local), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// Bug (#404, config): a machine-local workspace was edited in the team
// config.yaml and sent as a merge request, so the team file gained a name that
// local.yaml also defines and Load refused it. It is written to local.yaml.
func TestConfigSetLocalWritesLocalFileOnly(t *testing.T) {
	setupConfig(t, "", "workspaces:\n  mine:\n    directories: [/src/mine]\n")
	var out strings.Builder
	if err := ConfigCommand(&out, "mine", false, false, "set", []string{"network.allow", "example.test"}); err != nil {
		t.Fatalf("local set: %v", err)
	}
	b, _ := os.ReadFile(workspace.LocalPath())
	if !strings.Contains(string(b), "example.test") {
		t.Errorf("local.yaml not changed:\n%s", b)
	}
	if _, err := os.Stat(workspace.Path()); err == nil {
		t.Error("a machine-local change created the team config")
	}
	if !strings.Contains(out.String(), "machine-local") {
		t.Errorf("no note that the change is local: %q", out.String())
	}
}
