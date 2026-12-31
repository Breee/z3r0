package gitlab

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// glab mr create prints the token on stderr: OpenMR's error must not carry it.
func TestOpenMRErrorHidesGlabStderr(t *testing.T) {
	bin := t.TempDir()
	sh := "#!/bin/sh\necho 'PRIVATE-TOKEN " + leakSecret + "' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "glab"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("git not available:", err)
	}
	if err := exec.Command("git", "-C", dir, "remote", "add", "origin", "https://gitlab.example.com/g/app.git").Run(); err != nil {
		t.Fatal(err)
	}
	_, err := Forge{HostName: "gitlab.example.com"}.OpenMR(dir, "b", "t", "d")
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), leakSecret) || strings.Contains(err.Error(), "PRIVATE-TOKEN") {
		t.Errorf("OpenMR leaks glab stderr: %v", err)
	}
}
