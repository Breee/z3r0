package teamconfig

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fixture is a team config repo whose origin is a local bare repo.
type fixture struct{ dir, origin string }

func newFixture(t *testing.T) fixture {
	t.Helper()
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	dir := filepath.Join(root, "config")
	run(t, root, "git", "init", "-q", "--bare", "-b", Main, origin)
	run(t, root, "git", "init", "-q", "-b", Main, dir)
	run(t, dir, "git", "config", "user.email", "t@example.com")
	run(t, dir, "git", "config", "user.name", "t")
	must(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("workspaces:\n  dev:\n    directories: [/tmp/dev]\n"), 0o600))
	run(t, dir, "git", "add", "-A")
	run(t, dir, "git", "commit", "-q", "-m", "init")
	run(t, dir, "git", "remote", "add", "origin", origin)
	run(t, dir, "git", "push", "-q", "-u", "origin", Main)
	return fixture{dir: dir, origin: origin}
}

func run(t *testing.T, dir string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// change sets capabilities in config.yaml on the change branch.
func (f fixture) change(branch string, mr func(branch, title, body string) (string, error)) Change {
	file := filepath.Join(f.dir, "config.yaml")
	return Change{
		Dir:    f.dir,
		Branch: branch,
		Title:  "zero: test",
		Edit: func() error {
			return SetList(file, []string{"workspaces", "dev", "policy", "capabilities"}, []string{"ci.run"})
		},
		Validate: func() error { return nil },
		OpenMR:   mr,
	}
}

func okMR(branch, title, body string) (string, error) {
	return "https://gitlab.example.com/g/config/-/merge_requests/1", nil
}

func TestCleanChangePushesBranchAndOpensMR(t *testing.T) {
	f := newFixture(t)
	url, err := Run(f.change("zero/config-alice-2026-01-02", okMR))
	must(t, err)
	if !strings.HasSuffix(url, "/merge_requests/1") {
		t.Fatalf("url = %q", url)
	}
	if got := run(t, f.origin, "git", "branch", "--list", "zero/config-alice-2026-01-02"); !strings.Contains(got, "zero/config-alice") {
		t.Fatalf("branch not pushed: %q", got)
	}
	if got := run(t, f.origin, "git", "rev-parse", Main); got == "" {
		t.Fatal("origin main missing")
	}
	if head := run(t, f.dir, "git", "rev-parse", "--abbrev-ref", "HEAD"); head != Main {
		t.Fatalf("checkout = %s, want %s", head, Main)
	}
	// main on origin is unchanged: the change is not live until merged.
	mainCfg := run(t, f.origin, "git", "show", Main+":config.yaml")
	if strings.Contains(mainCfg, "ci.run") {
		t.Fatal("change reached main")
	}
}

func TestConflictingPullRefusesAndWritesNothing(t *testing.T) {
	f := newFixture(t)
	// A second clone pushes a conflicting change to main.
	other := t.TempDir()
	run(t, other, "git", "clone", "-q", f.origin, "o")
	o := filepath.Join(other, "o")
	run(t, o, "git", "config", "user.email", "t@example.com")
	run(t, o, "git", "config", "user.name", "t")
	must(t, os.WriteFile(filepath.Join(o, "config.yaml"), []byte("workspaces:\n  dev:\n    directories: [/tmp/other]\n"), 0o600))
	run(t, o, "git", "commit", "-qam", "remote edit")
	run(t, o, "git", "push", "-q", "origin", Main)
	// Local commit on main touching the same line: the pull will conflict.
	must(t, os.WriteFile(filepath.Join(f.dir, "config.yaml"), []byte("workspaces:\n  dev:\n    directories: [/tmp/local]\n"), 0o600))
	run(t, f.dir, "git", "commit", "-qam", "local edit")

	called := false
	_, err := Run(f.change("zero/config-alice-x", func(b, t, body string) (string, error) {
		called = true
		return "", nil
	}))
	if err == nil {
		t.Fatal("conflicting pull must refuse")
	}
	if called {
		t.Fatal("MR opened after a failed pull")
	}
	if !strings.Contains(err.Error(), "config not changed") {
		t.Fatalf("refusal does not say config is unchanged: %v", err)
	}
}

func TestRebaseInProgressRefusesWithCommands(t *testing.T) {
	f := newFixture(t)
	gd := run(t, f.dir, "git", "rev-parse", "--absolute-git-dir")
	must(t, os.MkdirAll(filepath.Join(gd, "rebase-merge"), 0o700))
	_, err := Run(f.change("zero/config-alice-x", okMR))
	if err == nil {
		t.Fatal("rebase in progress must refuse")
	}
	for _, want := range []string{"rebase --continue", "rebase --abort", "git -C " + f.dir + " status"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("refusal lacks %q: %v", want, err)
		}
	}
}

func TestDirtyTreeRefuses(t *testing.T) {
	f := newFixture(t)
	must(t, os.WriteFile(filepath.Join(f.dir, "scratch.txt"), []byte("x"), 0o600))
	if _, err := Run(f.change("zero/config-alice-x", okMR)); err == nil || !strings.Contains(err.Error(), "local changes") {
		t.Fatalf("dirty tree: %v", err)
	}
}

// fakeGit replaces runGit for one test: it records every git call and answers
// the calls Run makes, so the arguments are checked, not the source text.
// failPush makes the push fail, to walk the leave path.
func fakeGit(t *testing.T, failPush bool) *[][]string {
	t.Helper()
	var calls [][]string
	orig := runGit
	t.Cleanup(func() { runGit = orig })
	runGit = func(name string, args ...string) (string, error) {
		if name != "git" || len(args) < 2 {
			return "", errors.New("unexpected command " + name)
		}
		calls = append(calls, args)
		a := strings.Join(args[2:], " ")
		switch {
		case a == "rev-parse --is-inside-work-tree":
			return "true", nil
		case a == "rev-parse --absolute-git-dir":
			return t.TempDir(), nil
		case a == "rev-parse --abbrev-ref HEAD":
			return Main, nil
		case a == "status --porcelain", a == "ls-files --others --exclude-standard", a == "diff --cached -U0":
			return "", nil
		case a == "diff --cached --name-only":
			return "config.yaml", nil
		case strings.HasPrefix(a, "rev-parse --verify"):
			return "", errors.New("no such ref")
		case a == "ls-remote --heads origin":
			return "", nil
		case strings.HasPrefix(a, "push ") && failPush:
			return "", errors.New("rejected")
		}
		return "", nil
	}
	return &calls
}

// forcing reports whether a git call can rewrite a ref or discard work.
func forcing(args []string) bool {
	for _, a := range args {
		if a == "-f" || a == "--force" || a == "--force-with-lease" || a == "--hard" || a == "-D" || strings.HasPrefix(a, "+") || strings.HasPrefix(a, "--force=") {
			return true
		}
	}
	return false
}

func TestNeverForcePushes(t *testing.T) {
	for _, failPush := range []bool{false, true} {
		dir := t.TempDir()
		must(t, os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("workspaces: {}\n"), 0o600))
		calls := fakeGit(t, failPush)
		c := Change{
			Dir: dir, Branch: "zero/config-alice-f", Title: "t",
			Edit:     func() error { return nil },
			Validate: func() error { return nil },
			OpenMR:   okMR,
		}
		_, _ = Run(c)
		var pushes int
		for _, args := range *calls {
			if len(args) > 2 && args[2] == "push" {
				pushes++
			}
			if forcing(args) {
				t.Fatalf("failPush=%v: forcing git call: %v", failPush, args)
			}
		}
		if pushes != 1 {
			t.Fatalf("failPush=%v: %d pushes, want 1", failPush, pushes)
		}
		if failPush {
			var back bool
			for _, args := range *calls {
				if strings.Join(args[2:], " ") == "checkout -q "+Main {
					back = true
				}
			}
			if !back {
				t.Fatal("failed push must return to main with a plain checkout")
			}
		}
	}
}

func TestBackupIsNotCommitted(t *testing.T) {
	f := newFixture(t)
	c := f.change("zero/config-alice-b", okMR)
	inner := c.Edit
	c.Edit = func() error {
		must(t, os.WriteFile(filepath.Join(f.dir, "config.yaml.bak-1"), []byte("old"), 0o600))
		return inner()
	}
	_, err := Run(c)
	must(t, err)
	files := run(t, f.origin, "git", "ls-tree", "-r", "--name-only", "zero/config-alice-b")
	if strings.Contains(files, "bak") {
		t.Fatalf("backup committed: %s", files)
	}
}

func TestSecretIsNotCommitted(t *testing.T) {
	f := newFixture(t)
	c := f.change("zero/config-alice-s", okMR)
	inner := c.Edit
	c.Edit = func() error {
		must(t, inner())
		// A fake token shape; it must be refused and never printed.
		return os.WriteFile(filepath.Join(f.dir, "config.yaml"), []byte("workspaces:\n  dev:\n    directories: [/tmp/dev]\n    token: glpat-AAAAAAAAAAAAAAAAAAAAAAAA\n"), 0o600)
	}
	_, err := Run(c)
	if err == nil || !strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret not refused: %v", err)
	}
	if strings.Contains(err.Error(), "glpat-") {
		t.Fatal("refusal printed the secret")
	}
	branches := run(t, f.origin, "git", "branch", "--list", "zero/config-alice-s")
	if branches != "" {
		t.Fatal("branch with a secret was pushed")
	}
}

func TestNonAllowedFileRefused(t *testing.T) {
	f := newFixture(t)
	c := f.change("zero/config-alice-f", okMR)
	inner := c.Edit
	c.Edit = func() error {
		must(t, inner())
		return os.WriteFile(filepath.Join(f.dir, "notes.txt"), []byte("hi"), 0o600)
	}
	if _, err := Run(c); err == nil || !strings.Contains(err.Error(), "notes.txt") {
		t.Fatalf("non-allowed file: %v", err)
	}
}

func TestMRFailureLeavesBranchAndSaysSo(t *testing.T) {
	f := newFixture(t)
	_, err := Run(f.change("zero/config-alice-m", func(b, t, body string) (string, error) {
		return "", errors.New("no permission")
	}))
	if err == nil || !strings.Contains(err.Error(), "merge request failed") {
		t.Fatalf("mr failure: %v", err)
	}
	if head := run(t, f.dir, "git", "rev-parse", "--abbrev-ref", "HEAD"); head != Main {
		t.Fatalf("checkout = %s", head)
	}
}

func TestBranchName(t *testing.T) {
	got := Branch("alice", time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	if got != "zero/config-alice-2026-01-02" {
		t.Fatalf("Branch = %q", got)
	}
}

func TestSetListKeepsOtherKeysAndComments(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yaml")
	must(t, os.WriteFile(file, []byte("# team\nlitellm: https://llm.example.com\nworkspaces:\n  dev:\n    directories: [/a]\n    policy:\n      capabilities: [git.read]\n"), 0o600))
	must(t, SetList(file, []string{"workspaces", "dev", "policy", "capabilities"}, []string{"ci.run", "git.push"}))
	b, _ := os.ReadFile(file)
	s := string(b)
	for _, want := range []string{"# team", "litellm:", "directories:", "- ci.run", "- git.push"} {
		if !strings.Contains(s, want) {
			t.Errorf("result lacks %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "git.read") {
		t.Errorf("old value kept:\n%s", s)
	}
}

func TestSetListKeepsTwoSpaceIndent(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.yaml")
	must(t, os.WriteFile(file, []byte("workspaces:\n  dev:\n    directories:\n      - /a\n"), 0o600))
	must(t, SetList(file, []string{"workspaces", "dev", "policy", "capabilities"}, []string{"ci.run"}))
	b, _ := os.ReadFile(file)
	// The untouched lines keep their two-space indent.
	for _, want := range []string{"workspaces:\n  dev:\n    directories:\n      - /a\n"} {
		if !strings.HasPrefix(string(b), want) {
			t.Fatalf("indent changed:\n%s", b)
		}
	}
}

func TestFreeBranchSkipsTakenNames(t *testing.T) {
	f := newFixture(t)
	name := "zero/config-alice-2026-01-02"
	// A branch of the same name exists on origin: the next free name is -2.
	run(t, f.dir, "git", "push", "-q", "origin", Main+":refs/heads/"+name)
	got, err := freeBranch(f.dir, name)
	must(t, err)
	if got != name+"-2" {
		t.Fatalf("freeBranch = %q, want %s-2", got, name)
	}
	// A local branch of the -2 name pushes it to -3.
	run(t, f.dir, "git", "branch", name+"-2")
	got, err = freeBranch(f.dir, name)
	must(t, err)
	if got != name+"-3" {
		t.Fatalf("freeBranch = %q, want %s-3", got, name)
	}
}

func TestRefNames(t *testing.T) {
	out := "aaa\trefs/heads/main\nbbb\trefs/heads/zero/config-a-1\n"
	got := refNames(out)
	if len(got) != 2 || got[0] != "main" || got[1] != "zero/config-a-1" {
		t.Fatalf("refNames = %v", got)
	}
}

func TestSyncPullsLatestMain(t *testing.T) {
	f := newFixture(t)
	other := t.TempDir()
	run(t, other, "git", "clone", "-q", f.origin, "o")
	o := filepath.Join(other, "o")
	run(t, o, "git", "config", "user.email", "t@example.com")
	run(t, o, "git", "config", "user.name", "t")
	must(t, os.WriteFile(filepath.Join(o, "config.yaml"), []byte("workspaces:\n  dev:\n    directories: [/tmp/new]\n"), 0o600))
	run(t, o, "git", "commit", "-qam", "remote edit")
	run(t, o, "git", "push", "-q", "origin", Main)

	warn, err := Sync(f.dir)
	must(t, err)
	if warn != "" {
		t.Fatalf("warning on a clean pull: %q", warn)
	}
	if got := run(t, f.dir, "git", "log", "-1", "--format=%s"); got != "remote edit" {
		t.Fatalf("local main not pulled: %q", got)
	}
}

func TestSyncOfflineWarnsAndContinues(t *testing.T) {
	f := newFixture(t)
	must(t, os.RemoveAll(f.origin))
	before := run(t, f.dir, "git", "rev-parse", Main)
	warn, err := Sync(f.dir)
	if err != nil {
		t.Fatalf("offline must not refuse: %v", err)
	}
	if !strings.Contains(warn, "could not pull") || !strings.Contains(warn, "local config") {
		t.Fatalf("offline warning = %q", warn)
	}
	if run(t, f.dir, "git", "rev-parse", Main) != before {
		t.Fatal("local config moved while offline")
	}
}

func TestSyncDirtyTreeWarnsAndSkipsPull(t *testing.T) {
	f := newFixture(t)
	must(t, os.WriteFile(filepath.Join(f.dir, "scratch.txt"), []byte("x"), 0o600))
	warn, err := Sync(f.dir)
	if err != nil || !strings.Contains(warn, "local changes") {
		t.Fatalf("dirty tree: warn=%q err=%v", warn, err)
	}
}

func TestSyncRebaseInProgressRefuses(t *testing.T) {
	f := newFixture(t)
	gd := run(t, f.dir, "git", "rev-parse", "--absolute-git-dir")
	must(t, os.MkdirAll(filepath.Join(gd, "rebase-apply"), 0o700))
	_, err := Sync(f.dir)
	if err == nil || !strings.Contains(err.Error(), "rebase --abort") {
		t.Fatalf("rebase in progress must refuse with the commands: %v", err)
	}
}

func TestSyncConflictRefuses(t *testing.T) {
	f := newFixture(t)
	other := t.TempDir()
	run(t, other, "git", "clone", "-q", f.origin, "o")
	o := filepath.Join(other, "o")
	run(t, o, "git", "config", "user.email", "t@example.com")
	run(t, o, "git", "config", "user.name", "t")
	must(t, os.WriteFile(filepath.Join(o, "config.yaml"), []byte("workspaces:\n  dev:\n    directories: [/tmp/other]\n"), 0o600))
	run(t, o, "git", "commit", "-qam", "remote edit")
	run(t, o, "git", "push", "-q", "origin", Main)
	must(t, os.WriteFile(filepath.Join(f.dir, "config.yaml"), []byte("workspaces:\n  dev:\n    directories: [/tmp/local]\n"), 0o600))
	run(t, f.dir, "git", "commit", "-qam", "local edit")
	_, err := Sync(f.dir)
	if err == nil || !strings.Contains(err.Error(), "config not changed") {
		t.Fatalf("conflict must refuse: %v", err)
	}
}

func TestSyncLocalOnlyRepoIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	run(t, dir, "git", "init", "-q", "-b", Main, ".")
	warn, err := Sync(dir)
	if warn != "" || err != nil {
		t.Fatalf("no origin: warn=%q err=%v", warn, err)
	}
	warn, err = Sync(t.TempDir())
	if warn != "" || err != nil {
		t.Fatalf("not a repo: warn=%q err=%v", warn, err)
	}
}

func TestPushFailureReturnsToMainWithoutForce(t *testing.T) {
	f := newFixture(t)
	// origin refuses the push: a pre-receive hook rejects every ref.
	hook := filepath.Join(f.origin, "hooks", "pre-receive")
	must(t, os.WriteFile(hook, []byte("#!/bin/sh\necho no >&2\nexit 1\n"), 0o755))
	_, err := Run(f.change("zero/config-alice-p", okMR))
	if err == nil || !strings.Contains(err.Error(), "push of") || !strings.Contains(err.Error(), "stays on") {
		t.Fatalf("push failure: %v", err)
	}
	if head := run(t, f.dir, "git", "rev-parse", "--abbrev-ref", "HEAD"); head != Main {
		t.Fatalf("checkout = %s, want %s", head, Main)
	}
	if run(t, f.dir, "git", "branch", "--list", "zero/config-alice-p") == "" {
		t.Fatal("the commit's branch must stay for a retry")
	}
}
