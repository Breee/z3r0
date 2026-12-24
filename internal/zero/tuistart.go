package zero

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The start runs as a child without a terminal. Its step lines are the plain
// ones progress.go writes there: NAME ..., NAME: done (T), NAME: failed (T).
// gen tells which start a message belongs to: an old child must not speak to
// a new view.
type startLine struct {
	gen  int
	text string
}
type startExit struct {
	gen int
	err error
}
type startTick struct {
	gen int
	now time.Time
}

// startProc is the child the screen owns; the pure view never sees it.
type startProc struct {
	ch        chan tea.Msg
	cmd       *exec.Cmd
	done      chan struct{}
	quit      chan struct{}
	once      sync.Once
	finished  bool
	stopping  bool
	killAfter time.Duration
}

func (p *startProc) stopReads() {
	p.once.Do(func() { close(p.quit) })
}

// startKillAfter is how long SIGTERM gets before the group is killed. Tests
// shorten it.
var startKillAfter = 2 * time.Second

const (
	startRunning = iota
	startDone
	startFailed
)

type startStep struct {
	name   string
	state  int
	start  time.Time
	took   string
	seeded bool     // shown before the child speaks; the first real step replaces it
	kids   []string // indented lines the child printed under this step
}

// startView is pure: it holds what the child said and how it ended, and knows
// nothing about processes or the terminal.
type startView struct {
	verb          string // "up" for a start, "pause" for a teardown
	name          string
	kind          []string // the kind flag the start was given
	steps         []startStep
	out           []string
	now           time.Time
	ended, failed bool
	widened       bool
}

func newStartView(name string) *startView {
	return &startView{name: name, verb: "up", now: time.Now()}
}

// took() prints one of these three forms; nothing else ends a step line.
var startDuration = regexp.MustCompile(`^(?:[0-9]+(?:\.[0-9])?s|[0-9]+m[0-9]{2}s)$`)

// startMarker splits a plain line into the kind of step event it is. Anything
// that is not one of the three forms progress.go prints stays output.
func startMarker(line string) (kind, text, took string) {
	if n, ok := strings.CutSuffix(line, " ..."); ok && strings.TrimSpace(n) != "" {
		return "step", n, ""
	}
	for _, sep := range []string{": done (", ": failed ("} {
		n, t, ok := strings.Cut(line, sep)
		if !ok || n == "" {
			continue
		}
		t, ok = strings.CutSuffix(t, ")")
		if !ok || !startDuration.MatchString(t) {
			continue
		}
		if sep == ": failed (" {
			return "failed", n, t
		}
		return "done", n, t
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
		if n := len(s.steps); n > 0 && s.steps[n-1].seeded {
			s.steps = append([]startStep(nil), s.steps[:n-1]...)
		}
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
		// Indented lines are detail of the step above them: they form its
		// branch of the tree, not the output tail.
		if n := len(s.steps); n > 0 && strings.HasPrefix(text, "  ") && s.steps[n-1].state == startRunning {
			steps := append([]startStep(nil), s.steps...)
			steps[n-1].kids = append(append([]string(nil), steps[n-1].kids...), strings.TrimSpace(text))
			if len(steps[n-1].kids) > 6 {
				steps[n-1].kids = steps[n-1].kids[len(steps[n-1].kids)-6:]
			}
			s.steps = steps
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

func startTickCmd(gen int) tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(t time.Time) tea.Msg { return startTick{gen: gen, now: t} })
}

// nextStartMsg waits for the next line or exit from the child, as bubbletea's
// realtime example does. Each message re-arms it in home.Update. The process
// being done ends the wait, so the command never lives longer than the child.
func (m home) nextStartMsg() tea.Cmd {
	p := m.sp
	if p == nil {
		return nil
	}
	ch, done := p.ch, p.done
	buffered := func() tea.Msg {
		select {
		case msg, ok := <-ch:
			if ok {
				return msg
			}
		default:
		}
		return nil
	}
	return func() tea.Msg {
		if msg := buffered(); msg != nil {
			return msg
		}
		select {
		case msg, ok := <-ch:
			if ok {
				return msg
			}
		case <-done:
			// The final messages are queued before ch and done are closed.
			return buffered()
		}
		return nil
	}
}

// startArgs is the command a start runs: the kind of a new sandbox, and
// --approve only when the person pressed a on the widened lines.
func startArgs(name string, kind ...string) []string {
	return append([]string{"-w", name, "up"}, kind...)
}

// pauseArgs is the teardown: zero -w NAME down.
func pauseArgs(name string) []string {
	return []string{"-w", name, "down"}
}

// startCommand builds the child: its own session lets the screen stop the
// whole group without stopping itself.
func startCommand(exe, name string, env []string, kind ...string) *exec.Cmd {
	return commandOf(exe, startArgs(name, kind...), env)
}

func commandOf(exe string, args []string, env []string) *exec.Cmd {
	cmd := exec.Command(exe, args...)
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}

// beginStart starts zero up behind the screen and opens its start view. The
// child has no terminal: its lines become messages.
func (m *home) beginStart(name string, env []string) tea.Cmd {
	if m.sp != nil {
		m.sp.stopReads()
	}
	m.startGen++
	gen := m.startGen
	p := &startProc{
		ch:        make(chan tea.Msg, 64),
		done:      make(chan struct{}),
		quit:      make(chan struct{}),
		killAfter: startKillAfter,
	}
	send := func(msg tea.Msg) {
		select {
		case p.ch <- msg:
		case <-p.quit:
		}
	}
	var kind []string
	if m.startFlag != "" {
		kind = []string{m.startFlag}
	}
	if m.startKind != nil {
		kind = m.startKind
	}
	flags := kind
	if m.startApprove {
		flags = append(slices.Clone(kind), "--approve")
	}
	m.startFlag, m.startKind, m.startApprove = "", nil, false
	cmd := startCommand(m.exe, name, env, flags...)
	verb := "up"
	if m.pauseName != "" {
		cmd = commandOf(m.exe, pauseArgs(name), env)
		verb = "pause"
		m.pauseName = ""
	}
	p.cmd = cmd
	w := &lineWriter{fn: func(line string) { send(startLine{gen: gen, text: line}) }}
	cmd.Stdout, cmd.Stderr = w, w
	if err := cmd.Start(); err != nil {
		send(startLine{gen: gen, text: err.Error()})
		send(startExit{gen: gen, err: err})
		close(p.ch)
		close(p.done)
	} else {
		go func() {
			err := cmd.Wait()
			w.flush()
			send(startExit{gen: gen, err: err})
			close(p.ch)
			close(p.done)
		}()
	}
	m.mode, m.st = homeStart, newStartView(name)
	m.st.verb = verb
	m.st.kind = kind
	// Show work on the first frame: the child stays silent until its first
	// step, so a running step with a timer is seeded now. The child's first
	// step line closes it.
	seed := "starting " + name
	if verb == "pause" {
		seed = "stopping " + name
	}
	m.st.steps = []startStep{{name: seed, state: startRunning, start: time.Now(), seeded: true}}
	if verb == "pause" {
		// A teardown holds the workspace like a background action does.
		m.busy = maps.Clone(m.busy)
		if m.busy == nil {
			m.busy = map[string]string{}
		}
		m.busy[name] = "stopping " + name + " ..."
		m.msg = "stopping " + name + " ..."
	}
	m.msg = ""
	m.sp = p
	return tea.Batch(m.nextStartMsg(), startTickCmd(gen))
}

// stopStart signals the child's group, not just its main process, so tools it
// started are stopped too. The screen takes ctrl+c, so the child never sees it.
func (m home) stopStart() {
	p := m.sp
	if p == nil || p.finished || p.stopping || p.cmd == nil || p.cmd.Process == nil {
		return
	}
	select {
	case <-p.done: // already reaped: its group id may be reused
		p.finished = true
		return
	default:
	}
	p.stopping = true
	pid := p.cmd.Process.Pid
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	go func() {
		time.Sleep(p.killAfter)
		// A descendant may have ignored SIGTERM even though the child went.
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}()
}

// closeStart ends a start the screen still owns. It stops the child and waits
// for it before the screen goes away, so nothing is left in its own session.
func (m *home) closeStart() {
	p := m.sp
	if p == nil {
		return
	}
	p.stopReads()
	m.stopStart()
	<-p.done
	p.finished = true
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

// idleLine shows that a start is still working while no step runs: a spinner
// and the time since the last change. It is empty once the start has ended, or
// while a step is running (the step line already animates).
func (s startView) idleLine(w int) string {
	if s.ended || len(s.steps) == 0 {
		return ""
	}
	if last := s.steps[len(s.steps)-1]; last.state == startRunning {
		return ""
	}
	now := s.now
	if now.IsZero() {
		now = time.Now()
	}
	since := now.Sub(s.lastChange())
	n := now.UnixMilli() / 150
	mark := startSpin[((n%int64(len(startSpin)))+int64(len(startSpin)))%int64(len(startSpin))]
	secs := fmt.Sprintf("%ds", max(since, 0)/time.Second)
	return " " + cFrame.Render(mark) + " " + clipTo("working ...", max(w-8, 4)) + " " + cFaint.Render(secs)
}

// lastChange is when the view last changed: the end of the last finished step.
func (s startView) lastChange() time.Time {
	if n := len(s.steps); n > 0 && s.steps[n-1].state != startRunning {
		return s.steps[n-1].start.Add(parseTook(s.steps[n-1].took))
	}
	return s.now
}

// parseTook turns a step's "3.9s" or "1m05s" into a duration; zero when unknown.
func parseTook(t string) time.Duration {
	if d, err := time.ParseDuration(t); err == nil {
		return d
	}
	var m, sec int
	if _, err := fmt.Sscanf(t, "%dm%ds", &m, &sec); err == nil {
		return time.Duration(m)*time.Minute + time.Duration(sec)*time.Second
	}
	return 0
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
		for i, k := range st.kids {
			branch := "├─"
			if i == len(st.kids)-1 {
				branch = "└─"
			}
			lines = append(lines, "    "+cFaint.Render(branch+" "+clipTo(k, max(tw-8, 4))))
		}
	}
	if idle := s.idleLine(tw - 1); idle != "" {
		lines = append(lines, idle)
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
			for _, l := range startWrap("Check: zero -w "+s.name+" logs, then press u again.", tw-1) {
				lines = append(lines, " "+l)
			}
		default:
			end := s.name + " is running."
			if s.verb == "pause" {
				end = s.name + " is stopped."
			}
			for _, l := range startWrap(end, tw-1) {
				lines = append(lines, " "+cOK.Render(l))
			}
		}
		if s.widened {
			foot = cKey.Render("a") + cFaint.Render(" approve and start again · enter back")
		} else {
			foot = cKey.Render("enter") + cFaint.Render(" back")
		}
	}
	if s.verb != "pause" && !s.failed && !s.widened {
		// The next actions show from the start, so the person knows what to
		// press once the sandbox is up.
		next := "once it is up: o agent · v VS Code"
		if s.ended {
			next = "o open agent · v open VS Code · enter back"
		}
		lines = append(lines, "")
		for _, l := range startWrap(next, tw-1) {
			lines = append(lines, " "+cFaint.Render(l))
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
		m.mode = m.base()
		return m, nil
	}
	switch k {
	case "ctrl+c":
		if s.ended {
			m.mode = m.base()
			return m, m.load()
		}
		m.stopStart()
		m.mode = m.base()
		return m, m.nextStartMsg() // keep draining the child until it exits
	case "a":
		if s.ended && s.widened {
			m.startKind, m.startApprove = slices.Clone(s.kind), true
			return m, (&m).beginStart(s.name, nil)
		}
	case "enter":
		if s.ended {
			m.mode = m.base()
			return m, m.load()
		}
	case "o", "v":
		// Once a start has finished, the next actions work from here.
		if s.ended && !s.failed && !s.widened && s.verb != "pause" {
			action := "opencode"
			if k == "v" {
				action = "vscode"
			}
			m.mode, m.st = m.base(), nil
			mm, cmd := m.open(s.name, action, nil)
			return mm, cmd
		}
	}
	return m, nil
}
