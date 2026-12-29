package zero

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Item 9 (#402): a GitHub-origin folder must not get the GitLab sign-in line.
func TestNoForgeLineNamesGitHubNotGitLab(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	run("remote", "add", "origin", "https://github.com/example/app.git")
	if err := os.WriteFile(filepath.Join(dir, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Sandbox{Name: "zero-gh", Directories: []string{dir}}
	got := s.noForgeLine()
	if strings.Contains(got, "GitLab sign-in") {
		t.Fatalf("a GitHub folder got the GitLab sign-in line: %q", got)
	}
	if !strings.Contains(got, "no GitLab folder") {
		t.Fatalf("line does not say the folder is not GitLab: %q", got)
	}
}
