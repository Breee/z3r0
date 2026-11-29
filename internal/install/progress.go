package install

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// The script marks each phase with `::step TEXT` and its end with `::done TEXT`.
const (
	stepMark = "::step "
	doneMark = "::done "
)

// marker splits a script line into a marker's kind and text, or "" and the
// line itself.
func marker(line string) (string, string) {
	if t, ok := strings.CutPrefix(line, stepMark); ok {
		return "step", t
	}
	if t, ok := strings.CutPrefix(line, doneMark); ok {
		return "done", t
	}
	return "", line
}

// lineWriter hands what the script writes to fn, one line at a time.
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

// flush writes a last line the script left without a newline.
func (w *lineWriter) flush() {
	if len(w.buf) > 0 {
		w.fn(strings.TrimSuffix(string(w.buf), "\r"))
		w.buf = nil
	}
}

// plainWriter passes the script's lines through, with the markers spelled like
// the other lines so a log reads the same as before.
func plainWriter(out io.Writer) *lineWriter {
	return &lineWriter{fn: func(line string) {
		if kind, text := marker(line); kind != "" {
			fmt.Fprintf(out, "zero install: %s\n", text)
			return
		}
		fmt.Fprintln(out, line)
	}}
}

const (
	stepRunning = iota
	stepDone
	stepFailed
)

// progressStep is one step of the setup as the screen shows it.
type progressStep struct {
	text  string
	state int
	start time.Time
	took  time.Duration
}

// progressSpin turns while a step runs.
var progressSpin = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// progressLine is one line the script wrote: a marker's kind and text, or
// plain output.
type progressLine struct{ kind, text string }

// progressExit is the end of the script; err is nil when it succeeded.
type progressExit struct{ err error }

// progressTick is the clock the screen counts seconds with.
type progressTick struct{ now time.Time }

// progressModel is the install screen: the steps seen so far, the last lines
// of output and how it ended.
type progressModel struct {
	steps   []progressStep
	out     []string
	done    string
	ended   bool
	byEnter bool
	failed  bool
	w, h    int
	now     time.Time
}

func newProgress(w, h int) progressModel { return progressModel{w: w, h: h} }

func (m progressModel) Init() tea.Cmd { return progressTickCmd() }

func progressTickCmd() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(t time.Time) tea.Msg { return progressTick{t} })
}

func (m progressModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case progressTick:
		m.now = msg.now
		if m.ended {
			return m, nil
		}
		return m, progressTickCmd()
	case progressLine:
		return m.line(msg), nil
	case progressExit:
		m = m.closeStep(msg.err != nil)
		m.ended, m.failed = true, msg.err != nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "\x03":
			return m, tea.Quit
		case "enter", "esc", "q":
			if m.ended {
				if msg.String() == "enter" {
					m.byEnter = true
				}
				return m, tea.Quit
			}
		}
	}
	return m, nil
}

// closeStep ends the last step: done, or failed when the script failed.
func (m progressModel) closeStep(failed bool) progressModel {
	n := len(m.steps)
	if n == 0 {
		return m
	}
	steps := append([]progressStep(nil), m.steps...)
	s := &steps[n-1]
	end := m.now
	if end.IsZero() {
		end = time.Now()
	}
	s.took = max(end.Sub(s.start), 0)
	s.state = stepDone
	if failed {
		s.state = stepFailed
	}
	m.steps = steps
	return m
}

func (m progressModel) line(l progressLine) progressModel {
	switch l.kind {
	case "step":
		m = m.closeStep(false)
		now := m.now
		if now.IsZero() {
			now = time.Now()
		}
		m.steps = append(append([]progressStep(nil), m.steps...), progressStep{text: l.text, start: now})
	case "done":
		m = m.closeStep(false)
		m.done = l.text
	default:
		if strings.TrimSpace(l.text) == "" {
			return m
		}
		m.out = append(m.out, l.text)
		if n := len(m.out); n > 50 {
			m.out = append([]string(nil), m.out[n-50:]...)
		}
	}
	return m
}

// spin is the turning mark of a running step.
func (m progressModel) spin() string {
	n := int64(len(progressSpin))
	return progressSpin[((m.now.UnixMilli()/250)%n+n)%n]
}

func (m progressModel) stepLine(s progressStep, w int) string {
	took, mark, style := s.took, "✓", askGood
	switch s.state {
	case stepRunning:
		took, mark, style = max(m.now.Sub(s.start), 0), m.spin(), askFrame
	case stepFailed:
		mark, style = "✗", askDanger
	}
	secs := fmt.Sprintf("%ds", int(took.Seconds()))
	label := askClip(s.text, max(w-6-lipgloss.Width(secs), 4))
	return " " + style.Render(mark) + " " + label + " " + askFaint.Render(secs)
}

// progressLines draws the steps, the last lines of output and the end into h
// lines of w cells; the step that runs or failed stays in view.
func (m progressModel) progressLines(w, h int) []string {
	tw := max(w-1, 10)
	var lines []string
	at := 0
	for i, s := range m.steps {
		if i == len(m.steps)-1 {
			at = len(lines)
		}
		lines = append(lines, m.stepLine(s, tw))
	}
	if len(m.out) > 0 {
		out := m.out[max(len(m.out)-4, 0):]
		if m.failed {
			out = m.out[max(len(m.out)-10, 0):]
		}
		var wrapped []string
		for _, l := range out {
			for _, w := range askWrap(l, tw-2) {
				if m.failed {
					wrapped = append(wrapped, " "+w)
					continue
				}
				wrapped = append(wrapped, " "+askFaint.Render(w))
			}
		}
		// Only the last output lines that fit beside the steps: the tail is
		// what says why it failed.
		if n := max(max(h-1, 1)-len(m.steps)-1, 0); len(wrapped) > n {
			wrapped = wrapped[len(wrapped)-n:]
		}
		lines = append(lines, "")
		lines = append(lines, wrapped...)
	}
	if m.ended {
		at = len(lines)
		lines = append(lines, "")
		if m.failed {
			for _, l := range askWrap("Fix the line above, then run: sudo zero install.", tw-1) {
				lines = append(lines, " "+askDanger.Render(l))
			}
		} else {
			summary := m.done
			if summary == "" {
				summary = "zero is set up."
			}
			for _, l := range askWrap(summary, tw-1) {
				lines = append(lines, " "+askHead.Render(l))
			}
			lines = append(lines, " "+askKey.Render("Press enter")+askFaint.Render(" to go on"))
		}
	}
	bodyH := max(h-1, 1)
	if len(lines) > bodyH {
		top := min(max(at-bodyH/2, 0), len(lines)-bodyH)
		lines = lines[top : top+bodyH]
	}
	for len(lines) < bodyH {
		lines = append(lines, "")
	}
	foot := askKey.Render("ctrl+c") + askFaint.Render(" stop the setup")
	if m.ended {
		foot = askKey.Render("enter") + askFaint.Render(" close")
	}
	return append(lines, " "+foot)
}

func (m progressModel) frame() string {
	if m.w == 0 {
		return ""
	}
	if m.w < 20 || m.h < 8 {
		return "zero: the window is too small"
	}
	var out []string
	headH := 0
	if m.h >= 16 {
		out = append(out, askHeader([][2]string{{"zero", "setup"}, {"Stage", "installing"}}, m.w)...)
		headH = 6
	}
	bh := m.h - headH - 1
	out = append(out, askFrameBox("install", m.progressLines(m.w-2, bh-2), m.w, bh))
	out = append(out, askFaint.Render(lipgloss.NewStyle().MaxWidth(m.w).Render(" ")))
	return strings.Join(out, "\n")
}

func (m progressModel) View() tea.View {
	v := tea.NewView(m.frame())
	v.AltScreen = true
	v.WindowTitle = "zero install"
	return v
}

// installPlain runs the script with its output passed through, as before.
func installPlain(cmd *exec.Cmd) error {
	w := plainWriter(os.Stdout)
	cmd.Stdout, cmd.Stderr = w, os.Stderr
	err := cmd.Run()
	w.flush()
	return err
}

// tutorialAs offers the guided start as the login user, with the terminal
// attached; zero's screens never run as root.
func tutorialAs(lu, exe string) *exec.Cmd {
	c := exec.Command("sudo", "-u", lu, "-H", exe, "tutorial", "--offer")
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	// The screen runs as the login user, not root: pass only what a terminal
	// needs. XDG_* would point that user's screen at root's state and config.
	env := []string{"PATH=" + os.Getenv("PATH"), "TERM=" + os.Getenv("TERM")}
	for _, k := range []string{"LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	c.Env = env
	return c
}

// installScreen runs the script behind the install screen. ctrl+c leaves and
// stops the script, which no longer sees the terminal.
func installScreen(cmd *exec.Cmd, lu, exe string) error {
	p := tea.NewProgram(newProgress(0, 0))
	w := &lineWriter{fn: func(line string) {
		kind, text := marker(line)
		p.Send(progressLine{kind, text})
	}}
	cmd.Stdout, cmd.Stderr = w, w
	// The screen takes ctrl+c, so the script never sees it: it gets a process
	// group of its own and that group is signalled instead.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	waited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		w.flush()
		p.Send(progressExit{err})
		waited <- err
	}()
	res, err := p.Run()
	var scriptErr error
	if err == nil && res.(progressModel).ended {
		scriptErr = <-waited
	} else {
		// TERM first: the script's trap then prints why it stopped and which
		// gateways stayed down, and exits non-zero.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case scriptErr = <-waited:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			scriptErr = <-waited
		}
	}
	if err != nil {
		return err
	}
	if scriptErr == nil && res.(progressModel).byEnter {
		if err := tutorialAs(lu, exe).Run(); err != nil {
			fmt.Println("Next: type zero")
		}
	}
	return scriptErr
}
