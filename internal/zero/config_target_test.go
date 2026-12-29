package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// Bug (#404, config): a machine-local workspace (in local.yaml, no drop-in)
// was edited in the team config.yaml and sent as a merge request, so the team
// file gained a name that local.yaml also defines and Load refused it.
// A machine-local workspace must be edited in local.yaml.
func TestConfigSetTargetsLocalWorkspaceFile(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(state, "zero"), 0o700); err != nil {
		t.Fatal(err)
	}
	// the workspace lives only in local.yaml
	localFile := workspace.LocalPath()
	if err := os.MkdirAll(filepath.Dir(localFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(localFile, []byte("workspaces:\n  mine:\n    directories: [/src/mine]\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	file, at, local := configTarget("mine")
	if !local {
		t.Fatalf("mine is machine-local, but the target is team file %s", file)
	}
	if file != localFile {
		t.Errorf("target file %s, want %s", file, localFile)
	}
	if want := []string{"workspaces", "mine", "policy"}; !equalPath(at, want) {
		t.Errorf("path %v, want %v", at, want)
	}
}

// A team workspace keeps the team file and the merge-request path.
func TestConfigSetTargetsTeamWorkspaceFile(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	_, at, local := configTarget("team-app")
	if local {
		t.Fatal("a workspace absent from local.yaml is a team workspace")
	}
	if want := []string{"workspaces", "team-app", "policy"}; !equalPath(at, want) {
		t.Errorf("path %v, want %v", at, want)
	}
}

func equalPath(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ConfigSet of a machine-local workspace writes local.yaml and sends nothing:
// no team remote, no login, no merge request.
func TestConfigSetLocalWritesLocalFileOnly(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(workspace.LocalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(workspace.LocalPath(), []byte("workspaces:\n  mine:\n    directories: [/src/mine]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := ConfigSet(&out, "mine", "network.allow", []string{"example.test"}); err != nil {
		t.Fatalf("local set: %v", err)
	}
	b, _ := os.ReadFile(workspace.LocalPath())
	if !strings.Contains(string(b), "example.test") {
		t.Errorf("local.yaml not changed:\n%s", b)
	}
	if !strings.Contains(out.String(), "machine-local") {
		t.Errorf("no note that the change is local: %q", out.String())
	}
}
