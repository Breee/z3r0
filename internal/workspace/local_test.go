package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAutoCreatedWorkspaceIsLocal: a workspace zero creates by itself goes to
// the machine-local state file, never into the team config.yaml, so the team
// repo's tree stays clean and the next zero up still pulls (ADR 0089, point 5).
func TestAutoCreatedWorkspaceIsLocal(t *testing.T) {
	cfgHome := t.TempDir()
	stateHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_STATE_HOME", stateHome)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	team := "# team config\nworkspaces:\n  shared:\n    directories: [/tmp/shared]\n"
	if err := os.WriteFile(Path(), []byte(team), 0o600); err != nil {
		t.Fatal(err)
	}

	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.AddLocal("zero", &Workspace{Directories: []string{"/tmp/zero"}})
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}

	got, _ := os.ReadFile(Path())
	if string(got) != team {
		t.Fatalf("team config.yaml changed by an auto-created workspace:\n%s", got)
	}
	local, err := os.ReadFile(LocalPath())
	if err != nil || !strings.Contains(string(local), "zero") {
		t.Fatalf("local file missing the auto-created workspace: %v\n%s", err, local)
	}
	if !strings.HasPrefix(LocalPath(), stateHome) {
		t.Fatalf("local file %s is not in the state dir", LocalPath())
	}

	// Reload: both workspaces are visible, the local one is still local.
	c2, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c2.Workspaces["zero"] == nil || c2.Workspaces["shared"] == nil || !c2.IsLocal("zero") || c2.IsLocal("shared") {
		t.Fatalf("reload: %+v", c2.Workspaces)
	}

	// Removing the local workspace removes the local file, not config.yaml.
	delete(c2.Workspaces, "zero")
	if err := c2.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(LocalPath()); !os.IsNotExist(err) {
		t.Fatalf("empty local file should be removed: %v", err)
	}
	if got, _ := os.ReadFile(Path()); string(got) != team {
		t.Fatalf("config.yaml changed on removal of a local workspace:\n%s", got)
	}
}

// TestLocalWorkspaceNoTeamConfig: with only an auto-created workspace, zero
// does not create config.yaml at all.
func TestLocalWorkspaceNoTeamConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.AddLocal("zero", &Workspace{Directories: []string{"/tmp/zero"}})
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(Path()); !os.IsNotExist(err) {
		t.Fatalf("config.yaml must not be created for a local workspace: %v", err)
	}
}

// TestLocalNameClashRefused: a name in both the team config and the local
// file is a hard error naming both paths.
func TestLocalNameClashRefused(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(Path(), []byte("workspaces:\n  zero:\n    directories: [/tmp/a]\n"), 0o600)
	if err := os.MkdirAll(filepath.Dir(LocalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(LocalPath(), []byte("workspaces:\n  zero:\n    directories: [/tmp/b]\n"), 0o600)
	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), LocalPath()) || !strings.Contains(err.Error(), Path()) {
		t.Fatalf("clash must name both paths: %v", err)
	}
}
