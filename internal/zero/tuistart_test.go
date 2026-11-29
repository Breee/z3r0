package zero

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/workspace"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var startAnsi = regexp.MustCompile(`\x1b\[[0-9;]*m`)

var startBase = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)

func startAt(name string, lines ...string) *startView {
	s := newStartView(name)
	s.now = startBase
	for _, l := range lines {
		v := s.line(l)
		s = &v
	}
	return s
}

func startUpdate(s *startView, msg tea.Msg) *startView {
	v := s.update(msg)
	return &v
}

func startFrame(s *startView, w, h int) string {
	return startAnsi.ReplaceAllString((home{w: w, h: h, mode: homeStart, st: s}).frame(), "")
}

func startWidths(t *testing.T, out string, w int) {
	t.Helper()
	for _, l := range strings.Split(out, "\n") {
		if lipgloss.Width(l) > w {
			t.Errorf("%d cells: line too wide: %q", w, l)
		}
	}
}

func TestStartStepsAndTail(t *testing.T) {
	s := startAt("demo",
		"check gateway ...",
		"check gateway: done (0.3s)",
		"load policy ...",
		"start sandbox ...",
		"sandbox ready on port 41000",
	)
	if len(s.steps) != 3 || s.steps[0].name != "check gateway" || s.steps[1].name != "load policy" || s.steps[2].name != "start sandbox" {
		t.Fatalf("steps: %+v", s.steps)
	}
	if s.steps[0].state != startDone || s.steps[0].took != "0.3s" {
		t.Errorf("first step: %+v", s.steps[0])
	}
	if s.steps[1].state != startDone || s.steps[1].took == "" {
		t.Errorf("second step: %+v", s.steps[1])
	}
	if s.steps[2].state != startRunning {
		t.Errorf("last step not running: %+v", s.steps[2])
	}
	if !slices.Equal(s.out, []string{"sandbox ready on port 41000"}) {
		t.Errorf("tail: %v", s.out)
	}
	s = startUpdate(s, startTick{startBase.Add(3 * time.Second)})
	if !strings.Contains(startFrame(s, 80, 24), "3s") {
		t.Error("running step has no seconds")
	}
}

func TestStartFrames(t *testing.T) {
	running := startAt("demo",
		"check gateway ...", "check gateway: done (0.3s)",
		"load policy ...", "sandbox ready on port 41000",
	)
	running.now = startBase.Add(3 * time.Second)
	success := startAt("demo",
		"check gateway ...", "check gateway: done (0.3s)",
		"start sandbox ...", "start sandbox: done (0.4s)",
		"sandbox ready on port 41000",
	)
	success = startUpdate(success, startExit{})
	failed := startAt("demo",
		"check gateway ...", "check gateway: done (0.3s)",
		"old line that scrolls away",
		"gateway: docker-rootless",
		"policy: default",
		"image: pulling",
		"image: pulled",
		"network: starting",
		"runtime: looking for podman",
		"runtime: looking for docker",
		"start sandbox ...", "start sandbox: failed (0.3s)",
		"zero: sandbox failed to start: the runtime is missing",
	)
	failed = startUpdate(failed, startExit{errors.New("exit status 1")})
	widened := startAt("demo",
		"policy widens for demo:",
		"  + network example.org",
		"zero: policy widening not approved: no terminal to ask at",
	)
	widened = startUpdate(widened, startExit{errors.New("exit status 1")})

	cases := []struct {
		name, title string
		view        *startView
		want        []string
		absent      []string
	}{
		{"running", "start(demo)", running, []string{"check gateway", "✓", "0.3s", "sandbox ready on port 41000", "ctrl+c stop"}, []string{"enter back"}},
		{"success", "start(demo)", success, []string{"✓", "start sandbox", "0.4s", "demo is running.", "enter back"}, []string{"ctrl+c stop"}},
		{"failure", "start(demo)", failed, []string{"✗", "The start failed.", "Check: zero -c demo logs, then press u again.", "enter back"}, []string{"old line that scrolls away"}},
		{"widening", "start(demo)", widened, []string{"+ network example.org", "The rules widened.", "a approve in the terminal · enter back"}, []string{"--approve"}},
	}
	for _, size := range [][2]int{{80, 24}, {50, 18}} {
		for _, c := range cases {
			t.Run(fmt.Sprintf("%s/%dx%d", c.name, size[0], size[1]), func(t *testing.T) {
				out := startFrame(c.view, size[0], size[1])
				startWidths(t, out, size[0])
				for _, want := range c.want {
					if !strings.Contains(out, want) {
						t.Errorf("no %q in\n%s", want, out)
					}
				}
				for _, absent := range c.absent {
					if strings.Contains(out, absent) {
						t.Errorf("unexpected %q in\n%s", absent, out)
					}
				}
			})
		}
	}
}

func TestStartLongLinesWrap(t *testing.T) {
	long := "zero: sandbox failed to start: " + strings.Repeat("verylongword", 20)
	s := startAt("demo",
		"start sandbox ...",
		"start sandbox: failed (0.3s)",
		long,
	)
	s = startUpdate(s, startExit{errors.New("exit status 1")})
	for _, size := range [][2]int{{80, 24}, {50, 18}} {
		out := startFrame(s, size[0], size[1])
		startWidths(t, out, size[0])
		if !strings.Contains(out, "verylongwordverylongword") {
			t.Errorf("%dx%d: long line was cut rather than wrapped:\n%s", size[0], size[1], out)
		}
	}
}

func TestStartKeys(t *testing.T) {
	key := func(code rune, text string, mod ...tea.KeyMod) tea.KeyPressMsg {
		m := tea.KeyPressMsg{Code: code, Text: text}
		if len(mod) > 0 {
			m.Mod = mod[0]
		}
		return m
	}
	enter := key(tea.KeyEnter, "")
	m := home{w: 80, h: 24, mode: homeStart, st: newStartView("demo")}
	if n, cmd := m.Update(enter); n.(home).mode != homeStart || cmd != nil {
		t.Error("enter left a running start")
	}
	if n, cmd := m.Update(key('a', "a")); n.(home).mode != homeStart || cmd != nil {
		t.Error("a left a running start")
	}

	s := *m.st
	s.ended, s.widened = true, true
	m.st, m.sp = &s, &startProc{ch: make(chan tea.Msg)}
	if n, cmd := m.Update(key('a', "a")); n.(home).mode != homeList || cmd == nil {
		t.Error("a did not hand over to the terminal")
	}
	s.widened = true
	m.st = &s
	if n, cmd := m.Update(enter); n.(home).mode != homeList || cmd == nil {
		t.Error("enter did not close the end of the start")
	}

	m.st, m.sp = &s, &startProc{ch: make(chan tea.Msg)}
	if n, cmd := m.Update(key('c', "", tea.ModCtrl)); n.(home).mode != homeList || cmd == nil {
		t.Error("ctrl+c did not stop and leave the running start")
	}
}

func TestStartExitReloads(t *testing.T) {
	m := home{w: 80, h: 24, mode: homeStart, st: newStartView("demo")}
	n, cmd := m.Update(startExit{})
	if got := n.(home); !got.st.ended || cmd == nil {
		t.Errorf("exit did not end the view and reload: %+v", got.st)
	}
}

func TestUOpensStartView(t *testing.T) {
	o := &overview{c: &workspace.Config{Workspaces: map[string]*workspace.Workspace{
		"dev": {Directories: []string{"/src/dev"}},
	}}, rows: []wsRow{{Name: "dev", Status: "running", Current: true}}}
	n, _ := home{w: 80, h: 24}.Update(homeLoaded{o: o})
	m := n.(home)
	m.exe = "" // no binary here: the view opens and reports a failed start
	n, cmd := m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	got := n.(home)
	if got.mode != homeStart || got.st == nil || got.st.name != "dev" || cmd == nil {
		t.Errorf("u did not open the start view: mode %v, %+v", got.mode, got.st)
	}
}

func TestStartNeverApproves(t *testing.T) {
	src, err := os.ReadFile("tuistart.go")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(src, []byte("--approve")) {
		t.Error("the in-screen start must never pass --approve")
	}
	if !bytes.Contains(src, []byte(`m.sub("up "+s.name, "-c", s.name, "up")`)) {
		t.Error("approving must use the terminal form of zero up")
	}
}
