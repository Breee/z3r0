package gitlab

import (
	"os/exec"
	"testing"
)

// repoPath reads the configured origin, not an insteadOf rewrite: the URL
// zero parses is the one the repo is set to (#404 review).
func TestRepoPathIgnoresInsteadOf(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q", ".")
	run("remote", "add", "origin", "https://gitlab.example.com/g/p.git")
	run("config", "url.file:///tmp/elsewhere.git.insteadOf", "https://gitlab.example.com/g/p.git")
	if got := repoPath(dir); got != "g/p" {
		t.Errorf("repoPath = %q; want the project of the configured origin, g/p", got)
	}
}
