package zero

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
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

func TestStartMarkerForms(t *testing.T) {
	cases := []struct{ line, kind, name, took string }{
		{"check gateway ...", "step", "check gateway", ""},
		{"check gateway: done (0.3s)", "done", "check gateway", "0.3s"},
		{"image: done (12s)", "done", "image", "12s"},
		{"image: failed (1m02s)", "failed", "image", "1m02s"},
		{"policy: default", "", "policy: default", ""},
		{"gate: done (a while)", "", "gate: done (a while)", ""},
		{" ...", "", " ...", ""},
	}
	for _, c := range cases {
		kind, name, took := startMarker(c.line)
		if kind != c.kind || name != c.name || took != c.took {
			t.Errorf("%q: got (%q, %q, %q), want (%q, %q, %q)", c.line, kind, name, took, c.kind, c.name, c.took)
		}
	}
}

func TestLineWriter(t *testing.T) {
	var got []string
	w := &lineWriter{fn: func(s string) { got = append(got, s) }}
	if n, _ := w.Write([]byte("one\r\ntw")); n != 7 {
		t.Errorf("wrote %d bytes, want 7", n)
	}
	w.Write([]byte("o\nthree"))
	if !slices.Equal(got, []string{"one", "two"}) {
		t.Fatalf("lines before flush: %q", got)
	}
	w.flush()
	if !slices.Equal(got, []string{"one", "two", "three"}) {
		t.Errorf("after flush: %q", got)
	}
	w.flush()
	if len(got) != 3 {
		t.Errorf("second flush added a line: %q", got)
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
	s = startUpdate(s, startTick{now: startBase.Add(3 * time.Second)})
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
	failed = startUpdate(failed, startExit{err: errors.New("exit status 1")})
	widened := startAt("demo",
		"policy widens for demo:",
		"  + network example.org",
		"zero: policy widening not approved: no terminal to ask at",
	)
	widened = startUpdate(widened, startExit{err: errors.New("exit status 1")})

	cases := []struct {
		name, title string
		view        *startView
		want        []string
		absent      []string
	}{
		{"running", "start(demo)", running, []string{"check gateway", "✓", "0.3s", "sandbox ready on port 41000", "ctrl+c stop"}, []string{"enter back"}},
		{"success", "start(demo)", success, []string{"✓", "start sandbox", "0.4s", "demo is running.", "enter back"}, []string{"ctrl+c stop"}},
		{"failure", "start(demo)", failed, []string{"✗", "The start failed.", "Check: zero -w demo logs, then press u again.", "enter back"}, []string{"old line that scrolls away"}},
		{"widening", "start(demo)", widened, []string{"+ network example.org", "The rules widened.", "a approve and start again · enter back"}, []string{"--approve"}},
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
	s = startUpdate(s, startExit{err: errors.New("exit status 1")})
	for _, size := range [][2]int{{80, 24}, {50, 18}} {
		out := startFrame(s, size[0], size[1])
		startWidths(t, out, size[0])
		if !strings.Contains(out, "verylongwordverylongword") {
			t.Errorf("%dx%d: long line was cut rather than wrapped:\n%s", size[0], size[1], out)
		}
	}
}

// startScript writes a small sh child; it is the executable of the start, so
// zero's arguments (-w NAME up) go to the script, which ignores them.
func startScript(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "child.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

// pumpStart feeds the child's messages into the screen until it exits.
func pumpStart(t *testing.T, m *home) startExit {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		var msg tea.Msg
		select {
		case got, ok := <-m.sp.ch:
			if !ok {
				t.Fatal("start channel closed before exit")
			}
			msg = got
		case <-m.sp.done:
			select {
			case got, ok := <-m.sp.ch:
				if !ok {
					t.Fatal("start channel closed before exit")
				}
				msg = got
			default:
				t.Fatal("process was reaped without an exit message")
			}
		case <-timer.C:
			t.Fatal("start did not end")
		}
		n, _ := m.Update(msg)
		*m = n.(home)
		if ex, ok := msg.(startExit); ok {
			return ex
		}
	}
}

// firstStartLine waits for the child's first line, so tests know it is up.
func firstStartLine(t *testing.T, m *home) {
	t.Helper()
	select {
	case msg := <-m.sp.ch:
		n, _ := m.Update(msg)
		*m = n.(home)
	case <-time.After(5 * time.Second):
		t.Fatal("child printed no line")
	}
}

func TestStartLifecycle(t *testing.T) {
	old := startKillAfter
	startKillAfter = 50 * time.Millisecond
	defer func() { startKillAfter = old }()

	t.Run("normal exit with steps", func(t *testing.T) {
		script := startScript(t, `echo 'check gateway ...'
sleep 0.01
echo 'check gateway: done (0.0s)'
echo 'sandbox ready on port 41000'`)
		m := home{exe: script, w: 80, h: 24}
		m.beginStart("demo", nil)
		if ex := pumpStart(t, &m); ex.err != nil {
			t.Fatalf("exit: %v", ex.err)
		}
		if len(m.st.steps) != 1 || m.st.steps[0].state != startDone || m.st.steps[0].took != "0.0s" {
			t.Errorf("steps: %+v", m.st.steps)
		}
		if !slices.Equal(m.st.out, []string{"sandbox ready on port 41000"}) || !m.st.ended {
			t.Errorf("view: %+v", m.st)
		}
		if m.sp.cmd.ProcessState == nil || !m.sp.finished {
			t.Error("child was not reaped or not marked finished")
		}
	})

	t.Run("non-zero exit", func(t *testing.T) {
		script := startScript(t, `echo 'start sandbox ...'
echo 'start sandbox: failed (0.0s)'
exit 3`)
		m := home{exe: script, w: 80, h: 24}
		m.beginStart("demo", nil)
		if ex := pumpStart(t, &m); ex.err == nil {
			t.Fatal("a failing child reported no error")
		}
		if !m.st.ended || !m.st.failed || m.st.steps[0].state != startFailed {
			t.Errorf("view: %+v", m.st)
		}
	})

	t.Run("SIGTERM ends the child", func(t *testing.T) {
		script := startScript(t, `echo 'ready ...'
sleep 30`)
		m := home{exe: script, w: 80, h: 24}
		m.beginStart("demo", nil)
		firstStartLine(t, &m)
		begin := time.Now()
		m.stopStart()
		pumpStart(t, &m)
		if took := time.Since(begin); took > startKillAfter {
			t.Errorf("SIGTERM took %s, want under %s", took, startKillAfter)
		}
		if m.sp.cmd.ProcessState == nil {
			t.Error("child was not reaped after SIGTERM")
		}
	})

	t.Run("a child that traps TERM is killed", func(t *testing.T) {
		script := startScript(t, `trap '' TERM
echo 'ready ...'
while :; do sleep 1; done`)
		m := home{exe: script, w: 80, h: 24}
		m.beginStart("demo", nil)
		firstStartLine(t, &m)
		m.stopStart()
		pumpStart(t, &m)
		if m.sp.cmd.ProcessState == nil {
			t.Error("child that ignored SIGTERM was not killed")
		}
	})

	t.Run("stop is a no-op once finished", func(t *testing.T) {
		script := startScript(t, `echo 'check gateway ...'
echo 'check gateway: done (0.0s)'`)
		m := home{exe: script, w: 80, h: 24}
		m.beginStart("demo", nil)
		pumpStart(t, &m)
		state := m.sp.cmd.ProcessState
		m.stopStart()
		if m.sp.cmd.ProcessState != state {
			t.Error("stopStart touched a reaped child")
		}
	})
}

func TestStaleStartMessageIgnored(t *testing.T) {
	m := home{w: 80, h: 24, mode: homeStart, startGen: 2, st: newStartView("new"), sp: &startProc{}}
	n, cmd := m.Update(startLine{gen: 1, text: "old step ..."})
	got := n.(home)
	if len(got.st.steps) != 0 || cmd != nil {
		t.Errorf("old line reached the new view: %+v", got.st)
	}
	n, cmd = got.Update(startExit{gen: 1, err: errors.New("old")})
	got = n.(home)
	if got.sp.finished || cmd != nil {
		t.Error("old exit marked the new child finished")
	}
	n, cmd = got.Update(startLine{gen: 2, text: "fresh step ..."})
	got = n.(home)
	if len(got.st.steps) != 1 || cmd == nil {
		t.Errorf("current line was dropped: %+v", got.st)
	}
}

func TestStartEnvOnlyInChild(t *testing.T) {
	out := filepath.Join(t.TempDir(), "env.txt")
	script := startScript(t, `printf '%s|%s' "$Z3R0_TEST_EXTRA" "$Z3R0_TEST_OUT" > "$Z3R0_TEST_OUT"`)
	m := home{exe: script, w: 80, h: 24}
	m.beginStart("demo", []string{"Z3R0_TEST_EXTRA=hello", "Z3R0_TEST_OUT=" + out})
	pumpStart(t, &m)
	got, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello|"+out {
		t.Errorf("child env: %q", got)
	}
	for _, k := range []string{"Z3R0_TEST_EXTRA", "Z3R0_TEST_OUT"} {
		if _, ok := os.LookupEnv(k); ok {
			t.Errorf("%s leaked into the parent", k)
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
	s.kind = []string{"--docker"}
	m.st, m.sp = &s, &startProc{ch: make(chan tea.Msg), quit: make(chan struct{})}
	m.exe = "/bin/true"
	if n, cmd := m.Update(key('a', "a")); n.(home).mode != homeStart || cmd == nil || n.(home).st.ended {
		t.Error("a did not start again in the start view")
	} else if got := n.(home).sp.cmd.Args[1:]; !slices.Equal(got, []string{"-w", "demo", "up", "--docker", "--approve"}) || !slices.Equal(n.(home).st.kind, []string{"--docker"}) {
		t.Errorf("approved start: %v kind %v", got, n.(home).st.kind)
	} else {
		x := n.(home)
		x.closeStart()
	}
	m.exe = ""
	s.kind = nil
	s.widened = true
	m.st = &s
	if n, cmd := m.Update(enter); n.(home).mode != homeList || cmd == nil {
		t.Error("enter did not close the end of the start")
	}

	m.st, m.sp = &s, &startProc{ch: make(chan tea.Msg)}
	if n, cmd := m.Update(key('c', "", tea.ModCtrl)); n.(home).mode != homeList || cmd == nil {
		t.Error("ctrl+c did not stop and leave the running start")
	}

	s.ended = true
	m.st, m.sp = &s, &startProc{ch: make(chan tea.Msg)}
	if n, cmd := m.Update(key('c', "", tea.ModCtrl)); n.(home).mode != homeList || cmd == nil {
		t.Error("ctrl+c did not close a finished start like enter")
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
	}}, rows: []wsRow{{Name: "dev", Status: "running"}}}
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
	args := startArgs("demo")
	if !slices.Equal(args, []string{"-w", "demo", "up"}) {
		t.Fatalf("start args: %v", args)
	}
	cmd := startCommand("/bin/true", "demo", nil)
	if slices.Contains(cmd.Args, "--approve") || slices.Contains(cmd.Args, "-y") {
		t.Errorf("start command adds an approval flag: %v", cmd.Args)
	}
}

// A step shows the moment it starts, with its elapsed time, before it ends.
func TestStepShowsWhileRunning(t *testing.T) {
	s := startAt("demo", "creating the sandbox (the first time downloads its base system) ...")
	s.now = startBase.Add(7 * time.Second)
	out := startFrame(s, 80, 20)
	if !strings.Contains(out, "creating the sandbox") || !strings.Contains(out, "7s") {
		t.Errorf("running step not shown with elapsed time:\n%s", out)
	}
}

// Once the sandbox is up the next actions are on screen and o and v act on them.
func TestStartNextActions(t *testing.T) {
	s := startAt("demo", "demo ...", "demo: done (2.0s)")
	s.ended = true
	out := startFrame(s, 80, 20)
	for _, want := range []string{"o open agent", "v open VS Code", "enter back"} {
		if !strings.Contains(out, want) {
			t.Errorf("finished start has no %q:\n%s", want, out)
		}
	}
	m := home{w: 80, h: 24, mode: homeStart, st: s, exe: "/bin/true"}
	n, cmd := m.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	if got := n.(home); got.mode == homeStart || cmd == nil {
		t.Errorf("o did not open the agent after the start: mode %v", got.mode)
	}
}

// A failed start offers no next actions: they would not work.
func TestStartFailedNoNextActions(t *testing.T) {
	s := startAt("demo", "demo ...", "demo: failed (2.0s)")
	s.ended, s.failed = true, true
	out := startFrame(s, 80, 20)
	// the header hints name the keys everywhere; only the start box counts
	box := out[strings.Index(out, "┌"):]
	if strings.Contains(box, "open agent") || strings.Contains(box, "agent · ") {
		t.Errorf("failed start offers next actions:\n%s", box)
	}
}

// Between steps the view still shows that work goes on: a spinner that moves
// and the time since the last change.
func TestStartActivityIdle(t *testing.T) {
	s := startAt("demo", "creating the sandbox ...", "creating the sandbox: done (3.9s)")
	s.now = startBase.Add(8 * time.Second)
	a := startFrame(s, 80, 20)
	if !strings.Contains(a, "working ...") {
		t.Fatalf("idle start shows no activity:\n%s", a)
	}
	s2 := *s
	s2.now = s.now.Add(150 * time.Millisecond)
	if b := startFrame(&s2, 80, 20); a == b {
		t.Errorf("spinner did not move between frames")
	}
}

// The activity line is gone once the start has ended, and while a step runs.
func TestStartActivityEnded(t *testing.T) {
	s := startAt("demo", "creating the sandbox: done (3.9s)")
	s.ended = true
	if strings.Contains(startFrame(s, 80, 20), "working ...") {
		t.Error("ended start still shows activity")
	}
	r := startAt("demo", "creating the sandbox ...")
	if strings.Contains(startFrame(r, 80, 20), "working ...") {
		t.Error("running step shows the idle activity line")
	}
}

// TestStartTree checks that indented child lines hang under the running step
// and that the step they belong to closes into the tree.
func TestStartTree(t *testing.T) {
	s := startAt("demo", "creating the sandbox ...", "  sandbox Provisioning", "  sandbox Ready")
	kids := s.steps[0].kids
	if !slices.Equal(kids, []string{"sandbox Provisioning", "sandbox Ready"}) {
		t.Fatalf("kids: %q", kids)
	}
	out := startFrame(s, 80, 12)
	for _, want := range []string{"├─ sandbox Provisioning", "└─ sandbox Ready"} {
		if !strings.Contains(out, want) {
			t.Errorf("frame lacks %q:\n%s", want, out)
		}
	}
	done := startAt("demo", "creating the sandbox ...", "  sandbox Ready", "creating the sandbox: done (3.0s)")
	if len(done.steps[0].kids) != 1 || done.steps[0].state != startDone {
		t.Errorf("finished step: %+v", done.steps[0])
	}
}
