package zero

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var tutorialAnsi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func tutKey(k rune) tea.Msg {
	msg := tea.KeyPressMsg{Code: k}
	if k >= ' ' && k < 0x7f {
		msg.Text = string(k)
	}
	return msg
}

func tutPress(m tea.Model, keys ...any) (tutorial, bool) {
	var cmd tea.Cmd
	for _, k := range keys {
		msg := k.(tea.Msg)
		if r, ok := k.(rune); ok {
			msg = tutKey(r)
		}
		m, cmd = m.Update(msg)
	}
	return m.(tutorial), cmd != nil
}

func tutMsg(m tutorial, msg tea.Msg) tutorial {
	next, _ := m.Update(msg)
	return next.(tutorial)
}

func tutPlain(m tutorial) string { return tutorialAnsi.ReplaceAllString(m.frame(), "") }

func tutFit(t *testing.T, m tutorial) string {
	t.Helper()
	out := tutPlain(m)
	lines := strings.Split(out, "\n")
	if len(lines) != m.h {
		t.Errorf("%dx%d: %d lines in the frame", m.w, m.h, len(lines))
	}
	for _, l := range lines {
		if lipgloss.Width(l) > m.w {
			t.Errorf("%dx%d: line wider than the window: %q", m.w, m.h, l)
		}
	}
	return out
}

func tutSources(top, host string, choices []tutorialChoice) tutorialSources {
	return tutorialSources{
		repo: func() (string, string) { return top, host },
		list: func() []tutorialChoice { return choices },
		parts: partProbes{
			runtimes:   func() []string { return nil },
			helper:     func() bool { return false },
			config:     func() *workspace.Config { return &workspace.Config{} },
			gitLab:     func(*workspace.Config) (bool, string) { return false, "" },
			modelLogin: func() string { return "" },
		},
	}
}

func TestTutorialState(t *testing.T) {
	dir := t.TempDir()
	if got := tutorialAnswer(dir); got != "" {
		t.Fatalf("missing file answered %q", got)
	}
	if err := rememberTutorial(dir, "no"); err != nil {
		t.Fatal(err)
	}
	if got := tutorialAnswer(dir); got != "no" {
		t.Fatalf("answer = %q, want no", got)
	}
	if err := rememberTutorial(dir, "done"); err != nil {
		t.Fatal(err)
	}
	if got := tutorialAnswer(dir); got != "done" {
		t.Fatalf("answer = %q, want done", got)
	}
	b, err := os.ReadFile(filepath.Join(dir, "tutorial"))
	if err != nil || strings.TrimSpace(string(b)) != "done" {
		t.Fatalf("file = %q, %v", b, err)
	}
	st, err := os.Stat(filepath.Join(dir, "tutorial"))
	if err != nil || st.Mode().Perm()&0o077 != 0 {
		t.Errorf("state file is readable by others: %v %v", st, err)
	}

	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if !TutorialOfferable() {
		t.Error("a login without an answer is not offered")
	}
	if err := rememberTutorial(core.StateRoot(), "no"); err != nil {
		t.Fatal(err)
	}
	if TutorialOfferable() {
		t.Error("a login that said no is offered again")
	}
}

// --offer shows the offer unless the login answered no; done and no answer
// still show it (unlike a bare zero, which only offers when unanswered).
func TestTutorialOfferAnswer(t *testing.T) {
	dir := t.TempDir()
	if tutorialOfferBlocked(dir) {
		t.Error("no answer blocks the offer")
	}
	if err := rememberTutorial(dir, "done"); err != nil {
		t.Fatal(err)
	}
	if tutorialOfferBlocked(dir) {
		t.Error("a remembered done blocks the offer")
	}
	if err := rememberTutorial(dir, "no"); err != nil {
		t.Fatal(err)
	}
	if !tutorialOfferBlocked(dir) {
		t.Error("a remembered no does not block the offer")
	}
}

func TestTutorialOffer(t *testing.T) {
	src := tutSources("", "", nil)
	m := newTutorialWith(src, true)
	m.dir = t.TempDir()
	for _, size := range [][2]int{{100, 24}, {80, 24}, {50, 18}} {
		m.w, m.h = size[0], size[1]
		out := tutFit(t, m)
		for _, want := range []string{"guided start", "Do you want a short guided start?", "yes", "no (never ask again)", "not now", "esc not now"} {
			if !strings.Contains(out, want) {
				t.Errorf("%dx%d: no %q in\n%s", m.w, m.h, want, out)
			}
		}
	}
	m.w, m.h = 80, 24
	if n, _ := tutPress(m, tutKey('j')); n.choice != 1 {
		t.Errorf("j did not move: %d", n.choice)
	}
	if n, _ := tutPress(m, tutKey('k')); n.choice != 0 {
		t.Errorf("k did not move: %d", n.choice)
	}
	if n, _ := tutPress(m, tea.KeyPressMsg{Code: tea.KeyDown}); n.choice != 1 {
		t.Errorf("down did not move: %d", n.choice)
	}
	if n, _ := tutPress(m, tea.KeyPressMsg{Code: tea.KeyUp}); n.choice != 0 {
		t.Errorf("up did not move: %d", n.choice)
	}
	if n, quit := tutPress(m, tutKey('j'), tutKey('j'), tea.KeyEnter); n.choice != 2 || !quit || tutorialAnswer(n.dir) != "" {
		t.Errorf("not now wrote an answer: %q", tutorialAnswer(n.dir))
	}
	if n, quit := tutPress(m, tea.KeyEnter); !quit || n.offer || n.step != 0 {
		t.Errorf("yes did not start the guide: offer %v step %d", n.offer, n.step)
	}
	m.choice = 1
	if n, quit := tutPress(m, tea.KeyEnter); !quit || tutorialAnswer(n.dir) != "no" {
		t.Errorf("no was not remembered: %q", tutorialAnswer(n.dir))
	}
	q := newTutorialWith(src, true)
	q.dir = t.TempDir()
	if n, quit := tutPress(q, tea.KeyEscape); !quit || tutorialAnswer(n.dir) != "" {
		t.Errorf("esc was not not now: %q", tutorialAnswer(n.dir))
	}
}

func TestTutorialStepsFit(t *testing.T) {
	src := tutSources("/src/app", "git.example.org", []tutorialChoice{{name: "app", note: "/src/app", dirs: []string{"/src/app"}}})
	m := newTutorialWith(src, false)
	m.dir = t.TempDir()
	m = tutMsg(m, tutorialPartsMsg{[]partState{
		{Name: "Podman", State: partBad, Value: "not answering", Note: "fix: sudo zero install"},
		{Name: "Helper", State: partOK, Value: "running", Note: "zero's helper is running"},
		{Name: "GitLab", State: partBad, Value: "not signed in", Note: "gitlab: token expired"},
		{Name: "Model sign-in", State: partBad, Value: "missing", Note: "fix: opencode auth login"},
	}})
	for step, want := range []string{
		"locked sandbox", "not answering", "This directory is a Git repository",
		"which package sites", "hands over", "zero opencode",
	} {
		m.step = step
		for _, size := range [][2]int{{100, 24}, {80, 24}, {50, 18}} {
			m.w, m.h = size[0], size[1]
			out := tutFit(t, m)
			if !strings.Contains(out, want) || !strings.Contains(out, "enter next · esc back · q leave") {
				t.Errorf("step %d at %dx%d lacks %q in\n%s", step+1, m.w, m.h, want, out)
			}
			if !strings.Contains(out, "guided start ("+string(rune('1'+step))+" of 6)") {
				t.Errorf("step %d: no title in\n%s", step+1, out)
			}
		}
	}
}

func TestTutorialParts(t *testing.T) {
	m := newTutorialWith(tutSources("", "", nil), false)
	m.w, m.h, m.step = 80, 24, 1
	m.dir = t.TempDir()
	m = tutMsg(m, tutorialPartsMsg{[]partState{
		{Name: "Podman", State: partBad, Value: "not answering", Note: "fix: sudo zero install"},
		{Name: "Helper", State: partBad, Value: "not running", Note: "fix: zero up"},
		{Name: "GitLab", State: partBad, Value: "not signed in", Note: "gitlab: token expired"},
		{Name: "Model sign-in", State: partBad, Value: "missing", Note: "fix: opencode auth login"},
	}})
	out := tutPlain(m)
	for _, want := range []string{"Podman:", "not answering", "sudo zero install", "GitLab:", "not signed in",
		"glab auth login --hostname HOST --use-keyring", "Model sign-in:", "opencode auth login", "Press r to check again."} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if !strings.Contains(out, "Helper:") || !strings.Contains(out, "fix: zero up") {
		t.Errorf("red helper has no fix:\n%s", out)
	}
	m.src.parts.helper = func() bool { return true }
	r, cmd := m.Update(tutKey('r'))
	if cmd == nil {
		t.Fatal("r did not check again")
	}
	n := tutMsg(r.(tutorial), cmd())
	got := tutPlain(n)
	if !strings.Contains(got, "running") || strings.Contains(got, "fix: zero up") {
		t.Errorf("r did not replace the parts:\n%s", got)
	}
}

func TestTutorialRepo(t *testing.T) {
	src := tutSources("/src/app", "git.example.org", []tutorialChoice{{name: "app", note: "/src/app", dirs: []string{"/src/app"}}})
	m := newTutorialWith(src, false)
	m.w, m.h, m.step = 80, 24, 2
	out := tutPlain(m)
	for _, want := range []string{"/src/app", "git.example.org", "can push"} {
		if !strings.Contains(out, want) {
			t.Errorf("GitLab repo: no %q in\n%s", want, out)
		}
	}
	n := newTutorialWith(tutSources("/src/app", "", nil), false)
	n.w, n.h, n.step = 80, 24, 2
	if out := tutPlain(n); !strings.Contains(out, "/src/app") || !strings.Contains(out, "cannot push") {
		t.Errorf("no GitLab origin:\n%s", out)
	}
	none := newTutorialWith(tutSources("", "", nil), false)
	none.w, none.h, none.step = 50, 18, 2
	if out := tutPlain(none); !strings.Contains(out, "No Git repository here") || !strings.Contains(out, "press n") {
		t.Errorf("no repository:\n%s", out)
	}

	pick := newTutorialWith(tutSources("/src/app", "", []tutorialChoice{
		{name: "app", note: "/src/app", dirs: []string{"/src/app"}},
		{name: "web", note: "/src/web", dirs: []string{"/src/web"}},
	}), false)
	pick.w, pick.h, pick.step = 80, 24, 2
	if n, _ := tutPress(pick, tutKey('j')); n.choice != 1 {
		t.Fatalf("j did not pick the next workspace: %d", n.choice)
	}
	if n, _ := tutPress(pick, tutKey('k')); n.choice != 0 {
		t.Fatalf("k did not pick the previous workspace: %d", n.choice)
	}
}

func TestTutorialHandover(t *testing.T) {
	choices := []tutorialChoice{{name: "app", note: "/src/app", dirs: []string{"/src/app"}}}
	m := newTutorialWith(tutSources("/src/app", "", choices), false)
	m.w, m.h, m.step, m.dir = 80, 24, 4, t.TempDir()
	if n, quit := tutPress(m, tea.KeyEnter); !quit || !slices.Equal(n.args, []string{"-c", "app", "up"}) {
		t.Errorf("named hand-over: %v %v", n.args, quit)
	}

	current := newTutorialWith(tutSources("/src/app", "", []tutorialChoice{{note: "/src/app", dirs: []string{"/src/app"}}}), false)
	current.w, current.h, current.step = 80, 24, 4
	if n, quit := tutPress(current, tea.KeyEnter); !quit || !slices.Equal(n.args, []string{"up"}) {
		t.Errorf("current directory hand-over: %v %v", n.args, quit)
	}

	none := newTutorialWith(tutSources("", "", nil), false)
	none.w, none.h, none.step, none.dir = 80, 24, 4, t.TempDir()
	if n, quit := tutPress(none, tea.KeyEnter); quit || n.args != nil || n.step != 5 {
		t.Errorf("no workspace: args %v step %d", n.args, n.step)
	}
	if out := tutPlain(none); !strings.Contains(out, "No workspace to start yet") {
		t.Errorf("no workspace not said:\n%s", out)
	}
}

func TestTutorialKeys(t *testing.T) {
	m := newTutorialWith(tutSources("", "", nil), false)
	m.w, m.h, m.dir = 80, 24, t.TempDir()
	if n, _ := tutPress(m, tea.KeyEnter); n.step != 1 {
		t.Errorf("enter did not go on: step %d", n.step)
	} else if n, _ = tutPress(n, tea.KeyEscape); n.step != 0 {
		t.Errorf("esc did not go back: step %d", n.step)
	}
	left := newTutorialWith(tutSources("", "", nil), false)
	left.w, left.h, left.dir = 80, 24, t.TempDir()
	if n, quit := tutPress(left, tutKey('q')); !quit || tutorialAnswer(n.dir) != "" {
		t.Errorf("q without the offer wrote an answer: %q", tutorialAnswer(n.dir))
	}
	yes := newTutorialWith(tutSources("", "", nil), true)
	yes.w, yes.h, yes.dir = 80, 24, t.TempDir()
	if n, _ := tutPress(yes, tea.KeyEnter); n.offer || tutorialAnswer(n.dir) != "done" {
		t.Errorf("yes is not remembered: %q", tutorialAnswer(n.dir))
	}
	m.step = 3
	m.dir = t.TempDir()
	if n, quit := tutPress(m, tutKey('q')); !quit || tutorialAnswer(n.dir) != "" {
		t.Errorf("q in the middle wrote an answer: %q", tutorialAnswer(n.dir))
	}
	m.step = 5
	m.dir = t.TempDir()
	if n, quit := tutPress(m, tea.KeyEnter); !quit || tutorialAnswer(n.dir) != "done" {
		t.Errorf("the last step did not finish: %q", tutorialAnswer(n.dir))
	}
}

func TestTutorialPlain(t *testing.T) {
	var b bytes.Buffer
	TutorialPlain(&b)
	out := b.String()
	for _, want := range []string{"1. What zero is", "2. Checks", "3. First workspace", "4. What the agent may do",
		"5. Start", "6. Next", "glab auth login", "opencode auth login", "zero -c NAME up", "zero opencode", "zero rm", "zero tutorial"} {
		if !strings.Contains(out, want) {
			t.Errorf("plain text has no %q in\n%s", want, out)
		}
	}
	for _, word := range []string{"runtime", "gateway", "forge", "token", "policy"} {
		if strings.Contains(strings.ToLower(out), word) {
			t.Errorf("plain text says %q in\n%s", word, out)
		}
	}
}
