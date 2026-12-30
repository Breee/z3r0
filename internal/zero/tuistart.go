package zero

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Breee/z3r0/internal/core"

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

// startQuestion is the operation's question (a first run or a widened
// policy): the screen asks, and y or n answers it through the API.
type startQuestion struct {
	gen   int
	kind  string
	lines []string
}

// startAnswered: the question was answered; the operation goes on.
type startAnswered struct{ gen int }

// startProc is the operation the screen follows: its messages come from a
// poll of the API (ADR 0096). The pure view never sees it.
type startProc struct {
	ch       chan tea.Msg
	done     chan struct{}
	quit     chan struct{}
	once     sync.Once
	finished bool
	stopping bool
	op       string    // the operation ID on the server, "" before it starts
	answer   chan bool // the screen's answer to a question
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
	endErr        string         // why it failed, shown under "The start failed."
	question      *startQuestion // asked now; nil when nothing is asked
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

// update feeds the pure view with the messages the operation produces.
func (s startView) update(msg tea.Msg) startView {
	switch msg := msg.(type) {
	case startLine:
		return s.line(msg.text)
	case startQuestion:
		s.question = &msg
	case startAnswered:
		s.question = nil
	case startExit:
		s = s.closeStep(msg.err != nil, "")
		s.ended, s.failed = true, msg.err != nil
		if msg.err != nil {
			s.endErr = core.Clean(msg.err.Error())
		}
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

// nextStartMsg waits for the next message of the poll, as bubbletea's
// realtime example does. Each message re-arms it in home.Update. The poll
// ending ends the wait, so nothing outlives the operation.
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

// startArgs is the request of a start: the kind of a new sandbox, and
// approve only when the person pressed a on the widened lines.
func startArgs(name string, kind ...string) []string {
	return append([]string{"-w", name, "up"}, kind...)
}

// beginStart starts zero up through the API behind the screen and opens its
// start view. The operation's progress becomes the view's messages.
func (m *home) beginStart(name string, env []string) tea.Cmd {
	if m.sp != nil {
		m.sp.stopReads()
	}
	m.startGen++
	gen := m.startGen
	p := &startProc{
		ch:   make(chan tea.Msg, 64),
		done: make(chan struct{}),
		quit: make(chan struct{}),
	}
	var kind []string
	if m.startFlag != "" {
		kind = []string{m.startFlag}
	}
	if m.startKind != nil {
		kind = m.startKind
	}
	approve := m.startApprove
	policyOf := m.firstPolicy
	m.startFlag, m.startKind, m.startApprove, m.firstPolicy = "", nil, false, nil
	m.mode, m.st = homeStart, newStartView(name)
	m.st.verb = "up"
	m.st.kind = kind
	// Show work on the first frame: the first step line closes the seed.
	m.st.steps = []startStep{{name: "starting " + name, state: startRunning, start: time.Now(), seeded: true}}
	m.msg = ""
	m.sp = p
	p.answer = make(chan bool, 1)
	req := upRequestOf(kind, approve)
	req.Policy = policyOf
	go pollStart(p, gen, name, req)
	return tea.Batch(m.nextStartMsg(), startTickCmd(gen))
}

// upRequestOf is the body of an up started from the screen: the backend flag
// the kind question chose (kindFlag), and the approval the screen got.
func upRequestOf(kind []string, approve bool) UpRequest {
	req := UpRequest{Approve: approve}
	for _, k := range kind {
		for _, rt := range core.Runtimes {
			if kindFlag(rt) == k {
				req.Runtime = rt
			}
		}
	}
	return req
}

// prepareImageFn makes the image before the start; a test replaces it when it
// only checks the request.
var prepareImageFn = PrepareImage

// startFn starts an operation through the API; a test replaces it to see the
// request the screen sent.
var startFn = startOp

// pollStart runs up through the API and sends its progress as start messages.
// It ends with startExit; a question stops the poll until the screen answers
// it (see startAnswer).
func pollStart(p *startProc, gen int, name string, req UpRequest) {
	send := func(msg tea.Msg) bool {
		select {
		case p.ch <- msg:
			return true
		case <-p.quit:
			return false
		}
	}
	// the image is made here, as this user, off the screen's goroutine
	if req.ImageRef == "" {
		ref, err := prepareImageFn(name)
		if err != nil && !IsQuestion(err) {
			send(startLine{gen: gen, text: err.Error()})
			send(startExit{gen: gen, err: err})
			return
		}
		if err == nil {
			req.ImageRef = ref
		}
	}
	defer func() {
		close(p.ch)
		close(p.done)
	}()
	op, err := startFn("up", name, req)
	if err != nil {
		send(startLine{gen: gen, text: err.Error()})
		send(startExit{gen: gen, err: err})
		return
	}
	p.op = op.ID
	seen := 0
	answered := false // this stop has its answer already
	for {
		for ; seen < len(op.Progress); seen++ {
			if !send(startLine{gen: gen, text: op.Progress[seen]}) {
				return
			}
		}
		if e := opEnd(op); e != nil || op.State == "succeeded" {
			// image_required: the image is prepared and the up is sent once more
			if op.Error != nil && op.Error.Code == codeImageRequired && req.ImageRef == "" {
				ref, perr := prepareImageFn(name)
				if perr != nil {
					send(startExit{gen: gen, err: perr})
					return
				}
				req.ImageRef = ref
				if op, err = startFn("up", name, req); err != nil {
					send(startExit{gen: gen, err: err})
					return
				}
				p.op = op.ID
				seen = 0
				continue
			}
			send(startExit{gen: gen, err: e})
			return
		}
		// Each stop is asked once. A stop ends when the server leaves
		// needs_confirmation; a poll that still sees the answered stop does
		// not ask it again.
		if op.State != "needs_confirmation" {
			answered = false
		}
		if op.State == "needs_confirmation" && op.Result != nil && !answered {
			answered = true
			if !send(startQuestion{gen: gen, kind: op.Result.Kind, lines: op.Result.Lines}) {
				return
			}
			yes, cur, ended, err := waitKey(p, op.ID, func(text string) { send(startLine{gen: gen, text: text}) })
			if err != nil {
				send(startExit{gen: gen, err: lostStart(p, name, err, send, gen)})
				return
			}
			if ended {
				// the server stopped waiting (its timeout: a no); the question is over
				op, answered = cur, false
				if !send(startAnswered{gen: gen}) {
					return
				}
				continue
			}
			if err := answerOp(op.ID, yes); err != nil {
				send(startExit{gen: gen, err: err})
				return
			}
			// The server leaves needs_confirmation with the answer (Confirm), so
			// the stop is over: a next stop of this operation (a widen after a
			// first run) is a new question and must be asked.
			answered = false
			if !send(startAnswered{gen: gen}) {
				return
			}
		}
		time.Sleep(300 * time.Millisecond)
		if op, err = pollWithRetry(op.ID, func(text string) {
			send(startLine{gen: gen, text: text})
		}); err != nil {
			send(startExit{gen: gen, err: lostStart(p, name, err, send, gen)})
			return
		}
	}
}

// lostStart is the end of a start whose connection to zero-cp was lost, or
// whose operation zero-cp forgot after a restart. Once zero-cp answers again
// the workspace state is read and shown (the same read as workspace inspect),
// then the start ends with the error. Any other error is returned as it is.
func lostStart(p *startProc, name string, err error, send func(tea.Msg) bool, gen int) error {
	if !errors.Is(err, errNoAnswer) && !errors.Is(err, errOpGone) {
		return err
	}
	for {
		select {
		case <-p.quit:
			return err
		case <-time.After(time.Second):
		}
		lines, rerr := statusRead(name)
		if errors.Is(rerr, errNoAnswer) {
			continue
		}
		if rerr == nil {
			for _, l := range lines {
				if !send(startLine{gen: gen, text: l}) {
					return err
				}
			}
		}
		return err
	}
}

// waitKey waits for the screen's answer to the question of operation id. While
// it waits it reads the operation: when the server's stop has ended (its own
// timeout is a no), ended is true and no answer is sent.
func waitKey(p *startProc, id string, progress func(string)) (yes bool, cur Operation, ended bool, err error) {
	for {
		select {
		case yes = <-p.answer:
			return yes, cur, false, nil
		case <-p.quit:
			return false, cur, false, nil
		case <-time.After(time.Second):
		}
		cur, err = pollWithRetry(id, progress)
		if err != nil {
			return false, cur, false, err
		}
		if cur.State != "needs_confirmation" {
			return false, cur, true, nil
		}
	}
}

// answerStart gives the screen's answer to the question the poll waits on.
func (p *startProc) answerStart(yes bool) {
	select {
	case p.answer <- yes:
	default:
	}
}

// stopStart stops following the operation. The server keeps it running: the
// operations are the server's, and a stop of the view is not a cancel.
func (m home) stopStart() {
	p := m.sp
	if p == nil || p.finished || p.stopping {
		return
	}
	p.stopping = true
	p.stopReads()
}

// closeStart ends a start the screen still owns; it stops following it.
func (m *home) closeStart() {
	p := m.sp
	if p == nil {
		return
	}
	p.stopReads()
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

// questionLines draws the question of the operation: a first run shows the
// policy it proposes, a widened stop the lines that widen. The key line says
// how to answer.
func questionLines(q *startQuestion, tw int) []string {
	head := "The rules widen."
	if q.kind == "first_run" {
		head = "First run: zero proposes this policy."
	}
	var out []string
	for _, l := range startWrap(head, tw-1) {
		out = append(out, " "+cHead.Render(l))
	}
	for _, l := range q.lines {
		for _, part := range startWrap(l, tw-1) {
			out = append(out, " "+cFaint.Render(part))
		}
	}
	return append(out, " "+cKey.Render("y")+cFaint.Render(" approve · ")+cKey.Render("n")+cFaint.Render(" no (default)"), "")
}

// lines draws the steps, the output tail and the ending into h lines of w
// cells. The steps and the key line stay in view: it is the older output that
// makes room when the body is full.
func (s startView) lines(w, h int) []string {
	tw := max(w, 10)
	var lines []string
	if q := s.question; q != nil {
		lines = append(lines, questionLines(q, tw)...)
	}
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
	if s.question != nil {
		foot = cKey.Render("y") + cFaint.Render(" approve · ") + cKey.Render("n") + cFaint.Render(" no")
	}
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
			if s.endErr != "" {
				for _, l := range startWrap(s.endErr, tw-1) {
					lines = append(lines, " "+l)
				}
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
		foot = cKey.Render("enter") + cFaint.Render(" back")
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
		// a cancelled start opens nothing: drop the pending o or v so a
		// success that is still queued, or a later start, does not run it
		m.openNext, m.openAction = "", ""
		m.mode = m.base()
		return m, m.nextStartMsg() // keep draining the poll until it ends
	case "y", "n":
		if s.question != nil && m.sp != nil {
			m.sp.answerStart(k == "y")
			m.msg = ""
			s := m.st
			s.question = nil
			m.st = s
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
			// the start just came up: the row may not show it yet, so no second start
			return m.openNow(s.name, action, nil)
		}
	}
	return m, nil
}
