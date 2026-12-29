package zero

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/teamconfig"
)

// The team path (ADR 0089) against a real bare origin and a fake glab: a team
// change is pushed to its own branch, a merge request is opened, main is not
// changed, and a refused change pushes nothing. Live GitLab is not used.
func TestConfigTeamChangeOpensMergeRequest(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	cfg := filepath.Join(root, "cfg", "zero")
	bin := filepath.Join(root, "bin")
	calls := filepath.Join(root, "glab.calls")
	state := filepath.Join(root, "state")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "cfg"))
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("USER", "alice")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	must(os.MkdirAll(cfg, 0o700))
	must(os.MkdirAll(bin, 0o700))
	git(root, "init", "-q", "--bare", "-b", teamconfig.Main, origin)
	git(cfg, "init", "-q", "-b", teamconfig.Main, ".")
	git(cfg, "config", "user.email", "t@example.com")
	git(cfg, "config", "user.name", "t")
	must(os.WriteFile(filepath.Join(cfg, "config.yaml"), []byte("workspaces:\n  app:\n    directories: [/src/app]\n"), 0o600))
	git(cfg, "add", "-A")
	git(cfg, "commit", "-q", "-m", "init")
	git(cfg, "remote", "add", "origin", origin)
	git(cfg, "push", "-q", "-u", "origin", teamconfig.Main)

	glab := "#!/bin/sh\necho \"$*\" >> " + calls + "\ncase \"$*\" in\n" +
		"'mr create'*) echo https://gitlab.example.com/g/cfg/-/merge_requests/7;;\nesac\n"
	must(os.WriteFile(filepath.Join(bin, "glab"), []byte(glab), 0o755))
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	// the origin is a GitLab URL; git reaches the bare repo through a rewrite
	git(cfg, "remote", "set-url", "origin", "https://gitlab.example.com/g/cfg.git")
	git(cfg, "config", "url.file://"+origin+".insteadOf", "https://gitlab.example.com/g/cfg.git")

	var out strings.Builder
	if err := ConfigCommand(&out, "app", false, false, "set", []string{"network.allow", "example.test"}); err != nil {
		t.Fatalf("team set: %v", err)
	}
	if !strings.Contains(out.String(), "merge request: https://gitlab.example.com/g/cfg/-/merge_requests/7") {
		t.Errorf("no merge request URL printed: %q", out.String())
	}
	if !strings.Contains(out.String(), "not live for the team until it is merged") {
		t.Errorf("no not-live note: %q", out.String())
	}
	if b, _ := os.ReadFile(calls); !strings.Contains(string(b), "mr create") {
		t.Errorf("glab was not asked for a merge request:\n%s", b)
	}
	// the change is on its own branch; main keeps the team's config
	branch, err := exec.Command("git", "-C", origin, "branch", "--format=%(refname:short)").Output()
	must(err)
	if !strings.Contains(string(branch), "zero/config-alice-") {
		t.Fatalf("no change branch on origin: %s", branch)
	}
	mainCfg, err := exec.Command("git", "-C", origin, "show", teamconfig.Main+":config.yaml").Output()
	must(err)
	if strings.Contains(string(mainCfg), "example.test") {
		t.Errorf("main changed before the merge request is merged:\n%s", mainCfg)
	}

	// a refused change pushes nothing and asks glab nothing more
	before, _ := os.ReadFile(calls)
	if err := ConfigCommand(&out, "app", false, false, "set", []string{"capabilities", "bogus.cap"}); err == nil {
		t.Fatal("a bad capability was accepted")
	}
	if after, _ := os.ReadFile(calls); string(after) != string(before) {
		t.Errorf("a refused change asked glab:\n%s", after)
	}
}
