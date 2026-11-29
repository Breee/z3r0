// PoC 38 (#194): a start begun from the workspace screen shows its steps
// inside the screen. bubbletea v2 keeps the alt screen; the child runs without
// a terminal and its plain stderr lines drive a pure model.
//
//	poc38 [ok|fail|widen]       the screen (needs a terminal, else exit 2)
//	poc38 frame W H SCRIPT      print a canned frame, no terminal
package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

//go:embed child.sh
var childScript string

const name = "zero-demo"

var (
	cGood  = lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	cBad   = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	cKey   = lipgloss.NewStyle().Foreground(lipgloss.Color("12")).Bold(true)
	cFrame = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	cTitle = lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true)
	cFaint = lipgloss.NewStyle().Faint(true)
)

// lineWriter hands the child's output to fn, one line at a time.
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

// marker reads the plain lines internal/zero/progress.go writes without a
// terminal: "NAME ...", "NAME: done (T)" and "NAME: failed (T)".
func marker(line string) (kind, text, took string) {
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

const (
	stepRunning = iota
	stepDone
	stepFailed
)

type progressStep struct {
	name  string
	state int
	start time.Time
	took  string
}

type progressLine struct{ text string }
type progressExit struct{ err error }
type progressTick struct{ now time.Time }

// progressModel is pure: every update returns a new model, and it never
// touches the child or the terminal.
type progressModel struct {
	name                   string
	steps                  []progressStep
	out                    []string
	now                    time.Time
	w, h                   int
	ended, failed, refused bool
	stopped, byEnter, byA  bool
}

func newProgress(w, h int) progressModel {
	return progressModel{name: name, w: w, h: h}
}

func (m progressModel) Init() tea.Cmd { return tickCmd() }

func tickCmd() tea.Cmd {
	return tea.Tick(200*time.Millisecond, func(t time.Time) tea.Msg { return progressTick{t} })
}

func (m progressModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case progressTick:
		m.now = msg.now
		if !m.ended {
			return m, tickCmd()
		}
	case progressLine:
		return m.line(msg.text), nil
	case progressExit:
		m = m.closeStep(msg.err != nil, "")
		m.ended, m.failed = true, msg.err != nil
	case tea.KeyPressMsg:
		switch k := msg.String(); k {
		case "ctrl+c", "\x03":
			m.stopped = true
			return m, tea.Quit // main stops the child's process group
		case "enter", "esc", "q":
			if m.ended {
				m.byEnter = k == "enter"
				return m, tea.Quit
			}
		case "a":
			if m.ended && m.refused {
				m.byA = true
				return m, tea.Quit
			}
		}
	}
	return m, nil
}

func (m progressModel) closeStep(failed bool, took string) progressModel {
	n := len(m.steps)
	if n == 0 || m.steps[n-1].state != stepRunning {
		return m
	}
	steps := append([]progressStep(nil), m.steps...)
	s := &steps[n-1]
	s.took = took
	if s.took == "" && !s.start.IsZero() {
		end := m.now
		if end.IsZero() {
			end = time.Now()
		}
		s.took = fmt.Sprintf("%.1fs", max(end.Sub(s.start), 0).Seconds())
	}
	s.state = stepDone
	if failed {
		s.state = stepFailed
	}
	m.steps = steps
	return m
}

func (m progressModel) line(text string) progressModel {
	kind, text, took := marker(text)
	switch kind {
	case "step":
		m = m.closeStep(false, "")
		now := m.now
		if now.IsZero() {
			now = time.Now()
		}
		m.steps = append(append([]progressStep(nil), m.steps...), progressStep{name: text, state: stepRunning, start: now})
	case "done":
		m = m.closeStep(false, took)
	case "failed":
		m = m.closeStep(true, took)
	default:
		if strings.TrimSpace(text) == "" {
			return m
		}
		m.out = append(m.out, text)
		if len(m.out) > 50 {
			m.out = append([]string(nil), m.out[len(m.out)-50:]...)
		}
		if strings.Contains(text, "policy widening not approved") {
			m.refused = true
		}
	}
	return m
}

var spinMarks = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

func (m progressModel) spin(s progressStep) string {
	now := m.now
	if now.IsZero() {
		now = time.Now()
	}
	ms := now.UnixMilli() / 150
	return spinMarks[((ms%int64(len(spinMarks)))+int64(len(spinMarks)))%int64(len(spinMarks))]
}

func (m progressModel) stepLine(s progressStep, w int) string {
	mark, style, secs := "✓", cGood, s.took
	switch s.state {
	case stepRunning:
		mark, style = m.spin(s), cFrame
		d := max(m.now.Sub(s.start), 0)
		secs = fmt.Sprintf("%ds", int(d.Seconds()))
	case stepFailed:
		mark, style = "✗", cBad
	}
	label := clip(s.name, max(w-6-lipgloss.Width(secs), 4))
	return " " + style.Render(mark) + " " + label + " " + cFaint.Render(secs)
}

func clip(s string, w int) string {
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r)) > w {
		r = r[:len(r)-1]
	}
	return string(r)
}

// wrap breaks on words and then on runes, so no line is wider than w.
func wrap(s string, w int) []string {
	indent := ""
	for _, r := range s {
		if r != ' ' {
			break
		}
		indent += " "
	}
	s = strings.TrimLeft(s, " ")
	w -= lipgloss.Width(indent)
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
		for w > 0 && lipgloss.Width(string(r)) > w {
			n := len([]rune(clip(string(r), w)))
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

func pad(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

// frameBox frames the lines, with the title in the top edge, to w by h cells.
func frameBox(title string, lines []string, w, h int) string {
	in := w - 2
	t := clip(" "+title+" ", max(in-2, 0))
	fill := max(in-lipgloss.Width(t), 0)
	out := []string{cFrame.Render("┌"+strings.Repeat("─", fill/2)) + cTitle.Render(t) + cFrame.Render(strings.Repeat("─", fill-fill/2)+"┐")}
	for i := 0; i < h-2; i++ {
		l := ""
		if i < len(lines) {
			l = lines[i]
		}
		out = append(out, cFrame.Render("│")+pad(l, in)+cFrame.Render("│"))
	}
	out = append(out, cFrame.Render("└"+strings.Repeat("─", in)+"┘"))
	return strings.Join(out, "\n")
}

// body draws the steps, the output tail and the ending into h lines of w
// cells. The running or last step and the ending stay in view.
func (m progressModel) body(w, h int) []string {
	tw := max(w, 10)
	var lines []string
	at := 0
	for i, s := range m.steps {
		if i == len(m.steps)-1 {
			at = len(lines)
		}
		lines = append(lines, m.stepLine(s, tw-1))
	}
	if len(m.out) > 0 {
		n := 4
		if m.failed || m.refused {
			n = 8
		}
		out := m.out[max(len(m.out)-n, 0):]
		lines = append(lines, "")
		at = len(lines)
		for _, l := range out {
			for _, part := range wrap(l, tw-1) {
				lines = append(lines, " "+cFaint.Render(part))
			}
		}
	}
	if m.refused {
		lines = append(lines, "")
		for _, part := range wrap("press a to see and approve them in the terminal", tw-1) {
			lines = append(lines, " "+cKey.Render(part))
		}
	}
	if m.ended {
		lines = append(lines, "")
		if m.failed {
			lines = append(lines, " "+cBad.Render("start failed"))
		} else {
			lines = append(lines, " "+cGood.Render("ready"))
		}
		for _, part := range wrap("enter back", tw-1) {
			lines = append(lines, " "+cKey.Render(part))
		}
		at = len(lines) - 1
	}
	if len(lines) > h {
		top := min(max(at-h/2, 0), len(lines)-h)
		lines = lines[top : top+h]
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	return lines
}

func (m progressModel) frame() string {
	if m.w == 0 {
		return ""
	}
	if m.w < 20 || m.h < 8 {
		return "zero: the window is too small"
	}
	bh := m.h - 1
	foot := cKey.Render("ctrl+c") + cFaint.Render(" stop the child")
	if m.ended {
		foot = cKey.Render("enter") + cFaint.Render(" back")
	}
	return strings.Join([]string{
		frameBox("start("+m.name+")", m.body(m.w-2, max(bh-2, 1)), m.w, bh),
		" " + foot,
	}, "\n")
}

func (m progressModel) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	v.WindowTitle = "zero start"
	return v
}

// canned is a script of plain child lines and its exit code. No exit means
// the screen is caught in the middle of the start.
type canned struct {
	lines []string
	exit  bool
	code  int
	after time.Duration
}

var scripts = map[string]canned{
	"ok-midway": {
		lines: []string{
			"check gateway ...", "check gateway: done (0.3s)",
			"load policy ...", "load policy: done (0.2s)",
			"start sandbox ...", "gateway is docker-rootless",
		},
		after: 3 * time.Second,
	},
	"ok": {
		lines: []string{
			"check gateway ...", "check gateway: done (0.3s)",
			"load policy ...", "load policy: done (0.2s)",
			"start sandbox ...", "start sandbox: done (0.4s)",
			"gateway is docker-rootless", "sandbox ready on port 41000",
		},
		exit: true, after: time.Second,
	},
	"fail": {
		lines: []string{
			"check gateway ...", "check gateway: done (0.3s)",
			"load policy ...", "load policy: done (0.2s)",
			"start sandbox ...",
			"old line that scrolls away",
			"gateway: docker-rootless",
			"policy: default",
			"image: pulling",
			"image: pulled",
			"network: starting",
			"runtime: looking for docker",
			"runtime: looking for podman",
			"start sandbox: failed (0.3s)",
			"zero: sandbox failed to start: the runtime is missing; install a container runtime with sudo zero install",
		},
		exit: true, code: 1, after: time.Second,
	},
	"widen": {
		lines: []string{
			"policy widens for zero-demo:",
			"  + network example.org",
			"zero: policy widening not approved: no terminal to ask at; run: zero -c zero-demo up --approve",
		},
		exit: true, code: 1, after: time.Second,
	},
}

func frameMain(w, h int, script string) {
	c, ok := scripts[script]
	if !ok {
		fmt.Fprintln(os.Stderr, "poc38: unknown script:", script)
		os.Exit(1)
	}
	m := newProgress(w, h)
	base := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	m.now = base
	for _, l := range c.lines {
		m = m.line(l)
	}
	if c.exit {
		m = m.closeStep(c.code != 0, "")
		m.ended, m.failed = true, c.code != 0
	}
	m.now = base.Add(c.after)
	fmt.Println(m.frame())
}

func childFile() (string, func(), error) {
	f, err := os.CreateTemp("", "poc38-child-*.sh")
	if err != nil {
		return "", nil, err
	}
	clean := func() { _ = os.Remove(f.Name()) }
	if _, err := f.WriteString(childScript); err != nil {
		_ = f.Close()
		clean()
		return "", nil, err
	}
	if err := f.Chmod(0700); err != nil {
		_ = f.Close()
		clean()
		return "", nil, err
	}
	if err := f.Close(); err != nil {
		clean()
		return "", nil, err
	}
	return f.Name(), clean, nil
}

func run(mode string) int {
	path, clean, err := childFile()
	if err != nil {
		fmt.Fprintln(os.Stderr, "poc38:", err)
		return 1
	}
	defer clean()

	cmd := exec.Command("sh", path, mode)
	// No terminal for the child: stdin is a pipe with its write end closed,
	// stdout and stderr are pipes read by the line writer.
	inR, inW, err := os.Pipe()
	if err != nil {
		fmt.Fprintln(os.Stderr, "poc38:", err)
		return 1
	}
	_ = inW.Close()
	cmd.Stdin = inR
	p := tea.NewProgram(newProgress(0, 0))
	w := &lineWriter{fn: func(line string) { p.Send(progressLine{line}) }}
	cmd.Stdout, cmd.Stderr = w, w
	// The screen swallows ctrl+c. Signal the child's own session instead.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		_ = inR.Close()
		fmt.Fprintln(os.Stderr, "poc38:", err)
		return 1
	}
	_ = inR.Close()
	waited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		w.flush()
		p.Send(progressExit{err})
		waited <- err
	}()

	res, err := p.Run()
	end := res.(progressModel)
	var childErr error
	if err == nil && end.ended {
		childErr = <-waited
	} else {
		how := "SIGTERM"
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case childErr = <-waited:
		case <-time.After(2 * time.Second):
			how = "SIGKILL"
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			childErr = <-waited
		}
		fmt.Println("stopped the child (" + how + ")")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "poc38:", err)
		return 1
	}
	if end.byA {
		fmt.Printf("would run: zero -c %s up (in the terminal)\n", name)
		return 0
	}
	if end.stopped {
		return 1
	}
	if childErr != nil {
		return 1
	}
	return 0
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "frame" {
		if len(os.Args) != 5 {
			fmt.Fprintln(os.Stderr, "usage: poc38 frame W H SCRIPT")
			os.Exit(1)
		}
		w, _ := strconv.Atoi(os.Args[2])
		h, _ := strconv.Atoi(os.Args[3])
		frameMain(w, h, os.Args[4])
		return
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) {
		fmt.Fprintln(os.Stderr, "poc38: no terminal")
		os.Exit(2)
	}
	mode := "ok"
	if len(os.Args) > 1 {
		mode = os.Args[1]
	}
	os.Exit(run(mode))
}
