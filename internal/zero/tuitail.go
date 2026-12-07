package zero

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/Breee/z3r0/internal/core"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
)

// paneMax caps each followed buffer.
const paneMax = 500

// effects is what the detail view asks for; Update never runs them itself,
// only through Cmds. Tail and Agent return a channel that is closed when the
// source ends or Stop is called for its generation.
type effects interface {
	Tail(gen int, path string) <-chan string
	Agent(gen int, exe, name string) <-chan string
	Stop(gen int)
	StopAll()
}

type noEffects struct{}

func (noEffects) Tail(int, string) <-chan string          { return nil }
func (noEffects) Agent(int, string, string) <-chan string { return nil }
func (noEffects) Stop(int)                                {}
func (noEffects) StopAll()                                {}

type (
	tailOpened struct {
		gen   int
		agent bool
		ch    <-chan string
	}
	tailLine struct {
		gen   int
		agent bool
		line  string
		ch    <-chan string
	}
	tailEnded struct {
		gen   int
		agent bool
	}
)

// waitTail waits for one line; Update issues it again for every line.
func waitTail(gen int, agent bool, ch <-chan string) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		l, ok := <-ch
		if !ok {
			return tailEnded{gen, agent}
		}
		return tailLine{gen, agent, l, ch}
	}
}

// pane is a followed buffer in a viewport. follow is true while the view is
// at the bottom; new lines then keep it there.
type pane struct {
	vp     viewport.Model
	lines  []string
	follow bool
	ended  bool
}

func newPane() pane { return pane{vp: viewport.New(), follow: true} }

func (p pane) add(line string) pane {
	p.lines = append(p.lines, line)
	if len(p.lines) > paneMax {
		p.lines = append([]string(nil), p.lines[len(p.lines)-paneMax:]...)
	}
	// the viewport keeps and may change the slice it gets
	p.vp.SetContentLines(append([]string(nil), p.lines...))
	if p.follow {
		p.vp.GotoBottom()
	}
	return p
}

func (p pane) size(w, h int) pane {
	p.vp.SetWidth(max(w, 1))
	p.vp.SetHeight(max(h, 1))
	if p.follow {
		p.vp.GotoBottom()
	}
	return p
}

func (p pane) scroll(msg tea.KeyPressMsg) pane {
	p.vp, _ = p.vp.Update(msg)
	p.follow = p.vp.AtBottom()
	return p
}

func (p pane) bottom() pane {
	p.vp.GotoBottom()
	p.follow = true
	return p
}

// follow sends every complete line appended to path. It waits while the file
// does not exist and starts over when it shrinks. It ends when stop closes.
func follow(path string, every time.Duration, out chan<- string, stop <-chan struct{}) {
	defer close(out)
	var off int64
	var part []byte
	for {
		if f, err := os.Open(path); err == nil {
			if fi, err := f.Stat(); err == nil {
				if fi.Size() < off {
					off, part = 0, nil
				}
				if fi.Size() > off {
					if _, err := f.Seek(off, io.SeekStart); err == nil {
						b, _ := io.ReadAll(io.LimitReader(f, fi.Size()-off))
						off += int64(len(b))
						part = append(part, b...)
					}
				}
			}
			f.Close()
		}
		for {
			i := bytes.IndexByte(part, '\n')
			if i < 0 {
				break
			}
			l := string(bytes.TrimSpace(part[:i]))
			part = part[i+1:]
			if l == "" {
				continue
			}
			select {
			case out <- l:
			case <-stop:
				return
			}
		}
		select {
		case <-stop:
			return
		case <-time.After(every):
		}
	}
}

// tailKillAfter is how long the agent log child gets after SIGTERM.
var tailKillAfter = 2 * time.Second

// tailRunner owns the gate.log followers and the agent log children of the
// screen, per detail generation.
type tailRunner struct {
	mu    sync.Mutex
	stops map[int][]func()
}

func newTailRunner() *tailRunner { return &tailRunner{stops: map[int][]func(){}} }

func (r *tailRunner) add(gen int, stop func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stops[gen] = append(r.stops[gen], stop)
}

func (r *tailRunner) Tail(gen int, path string) <-chan string {
	ch, stop := make(chan string, 64), make(chan struct{})
	go follow(path, 200*time.Millisecond, ch, stop)
	var once sync.Once
	r.add(gen, func() { once.Do(func() { close(stop) }) })
	return ch
}

// Agent follows `zero -c NAME logs -f` as a child without a terminal, in its
// own session so that its whole group (zero and its ssh) can be ended.
func (r *tailRunner) Agent(gen int, exe, name string) <-chan string {
	ch := make(chan string, 64)
	cmd := exec.Command(exe, "-c", name, "logs", "-f")
	pr, pw, err := os.Pipe()
	if err != nil {
		ch <- err.Error()
		close(ch)
		return ch
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		ch <- err.Error()
		close(ch)
		return ch
	}
	pw.Close()
	done, waited := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ch)
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for sc.Scan() {
			select {
			case ch <- core.Clean(sc.Text()):
			case <-done:
				return
			}
		}
	}()
	go func() { cmd.Wait(); pr.Close(); close(waited) }()
	var once sync.Once
	r.add(gen, func() {
		once.Do(func() {
			close(done)
			pid := cmd.Process.Pid
			select {
			case <-waited:
				return // reaped: its group id may be reused
			default:
			}
			syscall.Kill(-pid, syscall.SIGTERM)
			select {
			case <-waited:
			case <-time.After(tailKillAfter):
				syscall.Kill(-pid, syscall.SIGKILL)
				<-waited
			}
		})
	})
	return ch
}

func (r *tailRunner) Stop(gen int) {
	r.mu.Lock()
	stops := r.stops[gen]
	delete(r.stops, gen)
	r.mu.Unlock()
	for _, s := range stops {
		s()
	}
}

func (r *tailRunner) StopAll() {
	r.mu.Lock()
	var gens []int
	for g := range r.stops {
		gens = append(gens, g)
	}
	r.mu.Unlock()
	for _, g := range gens {
		r.Stop(g)
	}
}
