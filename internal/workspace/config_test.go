package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRuntime(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	p := Path()
	write := func(yaml string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("workspaces:\n  api:\n    directories: [/tmp/api]\n    sandbox_backend: docker-rootless\n")
	c, err := Load()
	if err != nil || c.Workspaces["api"].SandboxBackend != "docker-rootless" {
		t.Fatalf("valid sandbox_backend: %v, %v", c, err)
	}
	write("workspaces:\n  api:\n    directories: [/tmp/api]\n    sandbox_backend: gvisor\n")
	_, err = Load()
	if err == nil || !strings.Contains(err.Error(), "workspace api") || !strings.Contains(err.Error(), "podman, docker-rootless, docker") {
		t.Fatalf("invalid sandbox_backend: %v", err)
	}
}

func TestLoadDirectories(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	p := Path()
	write := func(yaml string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("workspaces:\n  api:\n    directories: [/tmp/api]\n")
	c, err := Load()
	if err != nil {
		t.Fatalf("directories key: %v", err)
	}
	if got := c.Workspaces["api"].Directories; len(got) != 1 || got[0] != "/tmp/api" {
		t.Fatalf("directories key: %v", got)
	}
	write("workspaces:\n  api:\n    folders: [/tmp/api]\n")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "folders is now directories") {
		t.Fatalf("old folders key must be refused and named: %v", err)
	}
}

// TestDropins: a workspace may live in workspaces.d/<name>.yaml (ADR 0074).
func TestDropins(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(DropinDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	put := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(DropinDir(), file), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	reset := func() {
		t.Helper()
		os.RemoveAll(DropinDir())
		os.MkdirAll(DropinDir(), 0o700)
		os.WriteFile(Path(), []byte("workspaces:\n  inline:\n    directories: [/tmp/inline]\n"), 0o600)
	}

	reset()
	put("api.yaml", "directories: [/tmp/api]\nsandbox_backend: docker-rootless\n")
	c, err := Load()
	if err != nil {
		t.Fatalf("valid drop-in: %v", err)
	}
	if w := c.Workspaces["api"]; w == nil || w.SandboxBackend != "docker-rootless" || w.Directories[0] != "/tmp/api" {
		t.Fatalf("drop-in workspace: %+v", w)
	}
	if c.Workspaces["inline"] == nil {
		t.Fatal("inline workspace lost next to drop-ins")
	}

	reset()
	put("inline.yaml", "directories: [/tmp/other]\n")
	_, err = Load()
	if err == nil || !strings.Contains(err.Error(), "inline") || !strings.Contains(err.Error(), "inline.yaml") {
		t.Fatalf("duplicate name must name both paths: %v", err)
	}

	reset()
	put("-bad.yaml", "directories: [/tmp/x]\n")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "-bad.yaml") {
		t.Fatalf("invalid file name must be named: %v", err)
	}

	reset()
	put("notes.txt", "hello\n")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "notes.txt") {
		t.Fatalf("a non-yaml file must be refused and named: %v", err)
	}
}

// TestSaveKeepsComments: a write by zero keeps the user's comments and key
// order (ADR 0074).
func TestSaveKeepsComments(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	orig := "# mine: keep this line\nworkspaces:\n  api:\n    # the api repo\n    directories: [/tmp/api]\n"
	os.WriteFile(Path(), []byte(orig), 0o600)
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.Workspaces["api"].SandboxBackend = "docker-rootless"
	c.Workspaces["web"] = &Workspace{Directories: []string{"/tmp/web"}}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(Path())
	out := string(b)
	for _, want := range []string{"# mine: keep this line", "# the api repo", "sandbox_backend: docker-rootless", "# created by zero", "web:"} {
		if !strings.Contains(out, want) {
			t.Errorf("saved config lacks %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "api:") > strings.Index(out, "web:") {
		t.Errorf("key order changed:\n%s", out)
	}
}
