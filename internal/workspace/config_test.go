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
	write("workspaces:\n  api:\n    directories: [/tmp/api]\n    runtime: docker-rootless\n")
	c, err := Load()
	if err != nil || c.Workspaces["api"].Runtime != "docker-rootless" {
		t.Fatalf("valid runtime: %v, %v", c, err)
	}
	write("workspaces:\n  api:\n    directories: [/tmp/api]\n    runtime: gvisor\n")
	_, err = Load()
	if err == nil || !strings.Contains(err.Error(), "workspace api") || !strings.Contains(err.Error(), "podman, docker-rootless, docker") {
		t.Fatalf("invalid runtime: %v", err)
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
