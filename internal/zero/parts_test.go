package zero

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
	"github.com/Breee/z3r0/internal/workspace"
)

func plainHome(m home) string {
	return regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(m.frame(), "")
}

func testProbes() partProbes {
	cfg := &workspace.Config{LiteLLM: "https://llm.example.com",
		Workspaces: map[string]*workspace.Workspace{"a": {Models: []string{"m"}}}}
	return partProbes{
		runtimes: func() []string { return []string{"podman", "docker-rootless", "docker"} },
		reachable: func(string) bool {
			return true
		},
		helper: func() bool { return true },
		aiModels: func() bool {
			return false
		},
		config: func() *workspace.Config { return cfg },
		gitLab: func(*workspace.Config) (bool, string) {
			return true, "glab auth login --hostname git.example --use-keyring"
		},
		modelLogin: func() string { return "" },
	}
}

func TestCheapParts(t *testing.T) {
	p := testProbes()
	called := 0
	p.reachable = func(string) bool {
		called++
		return true
	}
	o := &overview{reachable: map[string]bool{
		openshell.Gateways["podman"]:          true,
		openshell.Gateways["docker-rootless"]: false,
		openshell.Gateways["docker"]:          true,
	}}
	parts := cheapParts(o, p)
	if called != 0 {
		t.Fatalf("asked a gateway %d times although the overview already knew", called)
	}
	want := map[string]string{
		"Podman": "ready", "Docker": "not answering", "System Docker": "ready",
		"Helper": "running", "AI models": "not answering",
	}
	for _, part := range parts {
		if v, ok := want[part.Name]; !ok || v != part.Value {
			t.Errorf("part %s = %q, want %q", part.Name, part.Value, v)
		}
		if part.Value == "not answering" && !strings.Contains(part.Note, "zero up") && !strings.Contains(part.Note, "sudo zero install") && !strings.Contains(part.Note, "litellm") {
			t.Errorf("no fix in %+v", part)
		}
	}
	if len(parts) != len(want) {
		t.Fatalf("parts = %+v", parts)
	}
	// Without an overview the fallback asks each gateway by name.
	parts = cheapParts(nil, p)
	if called != 3 || parts[0].Value != "ready" {
		t.Errorf("fallback: %d calls, first part %+v", called, parts[0])
	}
	// Only a workspace with models: [] (no models) leaves the part off, not
	// probed; a workspace without the key uses every model of the sign-in.
	cfg := &workspace.Config{LiteLLM: "https://llm.example.com",
		Workspaces: map[string]*workspace.Workspace{"a": {ModelsSet: true}}}
	p.config = func() *workspace.Config { return cfg }
	parts = cheapParts(o, p)
	if parts[4].State != partOff || parts[4].Value != "off" {
		t.Errorf("AI models with models: [] only: %+v", parts[4])
	}
}

func TestSlowParts(t *testing.T) {
	p := testProbes()
	parts := slowParts(nil, p)
	if len(parts) != 3 || parts[0].State != partBad || parts[0].Value != "not signed in" ||
		!strings.Contains(parts[0].Note, "glab auth login --hostname git.example --use-keyring") ||
		parts[1].State != partOK || parts[1].Value != "ok" {
		t.Fatalf("slow parts = %+v", parts)
	}
	// A config where every workspace uses the AI model service needs no
	// sign-in at the host (the same test as `zero doctor`).
	p.gitLab = func(*workspace.Config) (bool, string) { return false, "" }
	cfg := p.config()
	p.modelLogin = func() string { return "opencode auth login" }
	parts = slowParts(cfg, p)
	if parts[0].State != partOff || parts[0].Value != "no GitLab project" {
		t.Errorf("no GitLab project: %+v", parts[0])
	}
	if parts[1].State != partOff || parts[1].Value != "not needed" {
		t.Errorf("unneeded part %+v", parts[1])
	}
	parts = slowParts(nil, p)
	if parts[1].State != partBad || parts[1].Value != "missing" ||
		!strings.Contains(parts[1].Note, "opencode auth login") {
		t.Errorf("missing model sign-in: %+v", parts[1])
	}
}

func TestHomePartsFrame(t *testing.T) {
	p := testProbes()
	p.modelLogin = func() string { return "opencode auth login" }
	m := home{w: 100, h: 24, parts: cheapParts(&overview{reachable: map[string]bool{
		openshell.Gateways["podman"]: true,
	}}, p)}
	m.signIns = slowParts(nil, p)
	for _, size := range [][2]int{{120, 30}, {100, 24}, {80, 24}, {50, 18}} {
		m.w, m.h = size[0], size[1]
		out := plainHome(m)
		for _, l := range strings.Split(out, "\n") {
			if lipgloss.Width(l) > m.w {
				t.Errorf("%dx%d: line wider than the window: %q", m.w, m.h, l)
			}
		}
		if m.w >= 80 {
			for _, want := range []string{"Zero", "Podman", "Docker", "System Docker", "Helper", "AI models", "GitLab", "Model sign-in", "not answering", "not signed in", "missing"} {
				if !strings.Contains(out, want) {
					t.Errorf("%dx%d: no %q in\n%s", m.w, m.h, want, out)
				}
			}
		} else if strings.Contains(out, "Podman") || !strings.Contains(out, "? help") {
			t.Errorf("%dx%d: the info block must go, the help be named:\n%s", m.w, m.h, out)
		}
		if strings.Contains(out, "Workspace:") {
			t.Errorf("%dx%d: Workspace: is gone from the header:\n%s", m.w, m.h, out)
		}
	}
	// the reason of a part is in the header
	m.w, m.h = 120, 30
	if out := plainHome(m); !strings.Contains(out, "not signed in (glab auth login") {
		t.Errorf("no reason for the GitLab sign-in:\n%s", out)
	}
	m.w = 200
	if out := plainHome(m); !strings.Contains(out, "<enter>") || !strings.Contains(out, "Z3R0") {
		t.Errorf("hints and logo missing:\n%s", out)
	}
	m.w = 80
	if out := plainHome(m); strings.Contains(out, "<enter>") || !strings.Contains(out, "Z3R0") {
		t.Errorf("hints must go before the logo:\n%s", out)
	}
	m.w, m.h = 56, 24
	if out := plainHome(m); strings.Contains(out, "Z3R0") || !strings.Contains(out, "Helper") {
		t.Errorf("the logo must go before the info block:\n%s", out)
	}
}

// Unknown sign-ins are shown before the background check answers; its result
// is kept for a minute and no second check starts while one runs.
func TestHomeSignInCache(t *testing.T) {
	p := testProbes()
	asked := 0
	p.gitLab = func(*workspace.Config) (bool, string) {
		asked++
		return true, ""
	}
	m := home{w: 100, h: 24, loading: false, probes: p, parts: cheapParts(nil, p)}
	if out := plainHome(m); !strings.Contains(out, "…") {
		t.Errorf("unknown sign-ins not shown:\n%s", out)
	}
	n, cmd := m.Update(partsSignInStart{})
	if m = n.(home); cmd == nil || !m.signInRunning {
		t.Fatal("no background check started")
	}
	if n, again := m.Update(partsSignInStart{}); again != nil || n.(home).signInRunning != true {
		t.Fatal("a second check started while one runs")
	}
	res, ok := cmd().(partsSignIn)
	if !ok || asked != 1 {
		t.Fatalf("background check did not run: %v, asked %d times", cmd, asked)
	}
	n, _ = m.Update(res)
	if m = n.(home); m.signInRunning || m.signInAt.IsZero() || len(m.signIns) != 3 {
		t.Fatalf("answer not kept: %+v", m.signIns)
	}
	out := plainHome(m)
	if !strings.Contains(out, "signed in") || strings.Contains(out, "…") {
		t.Errorf("answer not shown:\n%s", out)
	}
	// The answer is reused on the next reloads.
	_, cmd = m.Update(homeTick{})
	if batch := cmd().(tea.BatchMsg); len(batch) != 2 {
		t.Errorf("recheck within a minute: %d commands", len(batch))
	}
	m.signInRunning = true
	_, cmd = m.Update(homeTick{})
	if batch := cmd().(tea.BatchMsg); len(batch) != 2 {
		t.Errorf("recheck while one runs: %d commands", len(batch))
	}
	// A minute later a new check starts and replaces the old answer.
	m.signInRunning = false
	m.signInAt = time.Now().Add(-2 * time.Minute)
	n, cmd = m.Update(homeTick{})
	if m = n.(home); !m.signInRunning {
		t.Fatal("no check after the answer grew old")
	}
	batch := cmd().(tea.BatchMsg)
	if len(batch) != 3 {
		t.Fatalf("expired answer: %d commands", len(batch))
	}
	res, ok = batch[2]().(partsSignIn)
	if !ok || asked != 2 {
		t.Fatalf("old answer not re-asked: %v, asked %d times", cmd, asked)
	}
	n, _ = m.Update(res)
	if m = n.(home); m.signInRunning || time.Since(m.signInAt) > time.Second {
		t.Error("the new answer did not refresh the timestamp")
	}
}

func TestHomeHelpParts(t *testing.T) {
	p := testProbes()
	p.modelLogin = func() string { return "opencode auth login" }
	parts := cheapParts(&overview{reachable: map[string]bool{openshell.Gateways["docker"]: false}}, p)
	m := home{w: 80, h: 80, mode: homeHelp, parts: parts} // the help scrolls; tall enough for all of it
	m.signIns = slowParts(nil, p)
	out := plainHome(m)
	for _, want := range []string{"parts:", "Podman", "Docker", "System Docker", "Helper", "AI models", "GitLab", "Model sign-in",
		"sudo zero install", "zero up", "glab auth login --hostname git.example --use-keyring", "opencode auth login"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in help:\n%s", want, out)
		}
	}
}

func TestPartGitLabNonGitLabRemote(t *testing.T) {
	dir := t.TempDir()
	if out, err := core.Sh("git", "-C", dir, "init"); err != nil {
		t.Fatalf("git init: %v (%s)", err, out)
	}
	if out, err := core.Sh("git", "-C", dir, "remote", "add", "origin", "[EMAIL_REDACTED]:Breee/z3r0.git"); err != nil {
		t.Fatalf("git remote add: %v (%s)", err, out)
	}
	cfg := &workspace.Config{
		Workspaces: map[string]*workspace.Workspace{
			"z3r0": {Directories: []string{dir}},
		},
	}
	needed, reason := partGitLab(cfg)
	if needed {
		t.Errorf("partGitLab returned needed=true for non-GitLab origin; reason=%q", reason)
	}
	if reason != "" {
		t.Errorf("partGitLab returned reason=%q, want empty", reason)
	}
}
