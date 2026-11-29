package zero

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The start runs as a child without a terminal. Its step lines are the plain
// ones progress.go writes there: NAME ..., NAME: done (T), NAME: failed (T).
type startLine struct{ text string }
type startExit struct{ err error }
type startTick struct{ now time.Time }

// startProc is the child the screen owns; the pure view never sees it.
type startProc struct {
	ch   chan tea.Msg
	cmd  *exec.Cmd
	done chan struct{}
}

const (
	startRunning = iota
	startDone
	startFailed
)

type startStep struct {
	name  string
	state int
	start time.Time
	took  string
}

// startView is pure: it holds what the child said and how it ended, and knows
// nothing about processes or the terminal.
type startView struct {
	name             string
	steps            []startStep
	out              []string
	now              time.Time
	ended, failed    bool
	widened, stopped bool
}

func newStartView(name string) *startView {
	return &startView{name: name, now: time.Now()}
}

// startMarker splits a plain line into the kind of step event it is.
func startMarker(line string) (kind, text, took string) {
	if t, ok := strings.CutSuffix(line, " ..."); ok {
		return "step", t, ""
	}
	if n, t, ok := strings.Cut(line, ": done ("); ok {
		if t, ok := strings.CutSuffix(t, ")"); ok {
			return "done", n, t
		}
	}
	if n, t, ok := strings.Cut(line, ": failed ("); ok {
		if t, ok := strings.CutSuffix(t, ")"); ok {
			return "failed", n, t
		}
	}
	return "", line, ""
}

func (s startView) closeStep(failed bool, took string) startView {
	n := len(s.steps)
	if n == 0 || s.steps[n-1].state != startRunning {
		return s
	}
	steps := append([]startStep(nil), s.steps...)
	st := &steps[n-1]
	st.took = took
	if st.took == "" && !st.start.IsZero() {
		end := s.now
		if end.IsZero() {
			end = time.Now()
		}
		st.took = fmt.Sprintf("%.1fs", max(end.Sub(st.start), 0).Seconds())
	}
	st.state = startDone
	if failed {
		st.state = startFailed
	}
	s.steps = steps
	return s
}

func (s startView) line(text string) startView {
	kind, text, took := startMarker(text)
	switch kind {
	case "step":
		s = s.closeStep(false, "")
		now := s.now
		if now.IsZero() {
			now = time.Now()
		}
		s.steps = append(append([]startStep(nil), s.steps...), startStep{name: text, state: startRunning, start: now})
	case "done":
		s = s.closeStep(false, took)
	case "failed":
		s = s.closeStep(true, took)
	default:
		if strings.TrimSpace(text) == "" {
			return s
		}
		// The refusal is replaced by plain words in the screen; the widening
		// lines above it stay.
		if strings.Contains(text, "policy widening not approved") {
			s.widened = true
			return s
		}
		s.out = append(s.out, text)
		if n := len(s.out); n > 50 {
			s.out = append([]string(nil), s.out[n-50:]...)
		}
	}
	return s
}

// update feeds the pure view with the messages the child produces.
func (s startView) update(msg tea.Msg) startView {
	switch msg := msg.(type) {
	case startLine:
		return s.line(msg.text)
	case startExit:
		s = s.closeStep(msg.err != nil, "")
		s.ended, s.failed = true, msg.err != nil
	case startTick:
		s.now = msg.now
	}
	return s
}

// lineWriter hands the child's output to fn one line at a time.
type lineWriter struct {
	fn  func(string)
	buf []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := strings.TrimSuffix(string(w.buf[:i]), "\r")
		w.buf = w.buf[i+1:]
		w.fn(line)
	}
}

func (w *lineWriter) flush() {
	if len(w.buf) > 0 {
		w.fn(strings.TrimSuffix(string(w.buf), "\r"))
		w.buf = nil
	}
}

func startTickCmd() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(t time.Time) tea.Msg { return startTick{t} })
}

// nextStartMsg waits for the next line or exit from the child, as bubbletea's
// realtime example does. Each message re-arms it in home.Update.
func (m home) nextStartMsg() tea.Cmd {
	if m.sp == nil {
		return nil
	}
	ch := m.sp.ch
	return func() tea.Msg { return <-ch }
}

// beginStart starts zero up behind the screen and opens its start view. The
// child has no terminal: its lines become messages, and its own session lets
// the screen stop it without stopping itself.
func (m *home) beginStart(name string, env []string) tea.Cmd {
	ch := make(chan tea.Msg, 64)
	cmd := exec.Command(m.exe, "-c", name, "up")
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	w := &lineWriter{fn: func(line string) { ch <- startLine{line} }}
	cmd.Stdout, cmd.Stderr = w, w
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	done := make(chan struct{})
	if err := cmd.Start(); err != nil {
		ch <- startLine{err.Error()}
		ch <- startExit{err}
		close(done)
	} else {
		go func() {
			err := cmd.Wait()
			w.flush()
			ch <- startExit{err}
			close(done)
		}()
	}
	m.mode, m.st = homeStart, newStartView(name)
	m.msg = ""
	m.sp = &startProc{ch: ch, cmd: cmd, done: done}
	return tea.Batch(m.nextStartMsg(), startTickCmd())
}

// stopStart signals the child's group, not just its main process, so tools it
// started are stopped too. The screen takes ctrl+c, so the child never sees it.
func (m home) stopStart() {
	if m.sp == nil || m.sp.cmd == nil || m.sp.cmd.Process == nil {
		return
	}
	pid, done := m.sp.cmd.Process.Pid, m.sp.done
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	go func() {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
	}()
}

var startSpin = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (s startView) stepLine(st startStep, w int) string {
	mark, style, secs := "✓", cOK, st.took
	switch st.state {
	case startRunning:
		now := s.now
		if now.IsZero() {
			now = time.Now()
		}
		n := now.UnixMilli() / 150
		mark, style = startSpin[((n%int64(len(startSpin)))+int64(len(startSpin)))%int64(len(startSpin))], cFrame
		secs = fmt.Sprintf("%ds", max(now.Sub(st.start), 0)/time.Second)
	case startFailed:
		mark, style = "✗", cBad
	}
	name := clipTo(st.name, max(w-6-lipgloss.Width(secs), 4))
	return " " + style.Render(mark) + " " + name + " " + cFaint.Render(secs)
}

// startWrap breaks s into lines of at most w cells, at spaces and then at
// letters, so even one very long word never runs past the frame.
func startWrap(s string, w int) []string {
	indent := ""
	for _, r := range s {
		if r != ' ' {
			break
		}
		indent += " "
	}
	s, w = strings.TrimLeft(s, " "), max(w-lipgloss.Width(indent), 1)
	var words []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && lipgloss.Width(line+" "+word) > w {
			words = append(words, line)
			line = word
			continue
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	words = append(words, line)
	var out []string
	add := func(l string) { out = append(out, indent+l) }
	for _, l := range words {
		r := []rune(l)
		for lipgloss.Width(string(r)) > w {
			n := len([]rune(clipTo(string(r), w)))
			if n == 0 {
				n = 1
			}
			add(string(r[:n]))
			r = r[n:]
		}
		add(string(r))
	}
	return out
}

// lines draws the steps, the output tail and the ending into h lines of w
// cells. The steps and the key line stay in view: it is the older output that
// makes room when the body is full.
func (s startView) lines(w, h int) []string {
	tw := max(w, 10)
	var lines []string
	for _, st := range s.steps {
		lines = append(lines, s.stepLine(st, tw-1))
	}
	n := 4
	if s.failed || s.widened {
		n = 8
	}
	outAt, outEnd := len(lines), len(lines)
	if len(s.out) > 0 {
		lines = append(lines, "")
		outAt = len(lines)
		for _, l := range s.out[max(len(s.out)-n, 0):] {
			for _, part := range startWrap(l, tw-1) {
				lines = append(lines, " "+cFaint.Render(part))
			}
		}
		outEnd = len(lines)
	}
	foot := cKey.Render("ctrl+c") + cFaint.Render(" stop")
	if s.ended {
		lines = append(lines, "")
		switch {
		case s.widened:
			for _, l := range startWrap("The rules widened.", tw-1) {
				lines = append(lines, " "+cHead.Render(l))
			}
		case s.failed:
			for _, l := range startWrap("The start failed.", tw-1) {
				lines = append(lines, " "+l)
			}
			for _, l := range startWrap("Check: zero -c "+s.name+" logs, then press u again.", tw-1) {
				lines = append(lines, " "+l)
			}
		default:
			for _, l := range startWrap(s.name+" is running.", tw-1) {
				lines = append(lines, " "+cOK.Render(l))
			}
		}
		if s.widened {
			foot = cKey.Render("a") + cFaint.Render(" approve in the terminal · enter back")
		} else {
			foot = cKey.Render("enter") + cFaint.Render(" back")
		}
	}
	body := max(h-1, 1) // the key line is always the last line
	if len(lines) > body {
		drop := min(len(lines)-body, outEnd-outAt)
		if drop > 0 {
			lines = append(lines[:outAt], lines[outAt+drop:]...)
		}
		if len(lines) > body {
			lines = lines[len(lines)-body:]
		}
	}
	for len(lines) < body {
		lines = append(lines, "")
	}
	return append(lines, " "+foot)
}

// startKey handles keys in the start view. The view cannot be left while the
// child runs, except by stopping it with ctrl+c.
func (m home) startKey(k string) (tea.Model, tea.Cmd) {
	s := m.st
	if s == nil {
		m.mode = homeList
		return m, nil
	}
	switch k {
	case "ctrl+c":
		m.stopStart()
		m.st.stopped, m.mode = true, homeList
		return m, m.nextStartMsg() // keep draining the child until it exits
	case "a":
		if s.ended && s.widened {
			m.mode = homeList
			return m, m.sub("up "+s.name, "-c", s.name, "up")
		}
	case "enter":
		if s.ended {
			m.mode = homeList
			return m, m.load()
		}
	}
	return m, nil
}
