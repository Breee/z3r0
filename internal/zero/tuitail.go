package zero

import (
	"sync"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
)

// paneMax caps each followed buffer.
const paneMax = 500

// effects is what the detail view asks for; Update never runs them itself,
// only through Cmds. Tail and Agent return a channel that is closed when the
// source ends or Stop is called for its generation.
type effects interface {
	Tail(gen int, name string) <-chan string
	Agent(gen int, name string) <-chan string
	Stop(gen int)
	StopAll()
}

type noEffects struct{}

func (noEffects) Tail(int, string) <-chan string  { return nil }
func (noEffects) Agent(int, string) <-chan string { return nil }
func (noEffects) Stop(int)                        {}
func (noEffects) StopAll()                        {}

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

// tailRunner owns the API followers of the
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

// Tail follows the gate's activity through the API: the cursor of
// /v1/workspaces/{id}/activity (ADR 0096: no file read, no child process).
func (r *tailRunner) Tail(gen int, name string) <-chan string {
	return r.follow(gen, name, true)
}

// Agent follows the agent's web log through the API, the cursor of
// /v1/workspaces/{id}/logs.
func (r *tailRunner) Agent(gen int, name string) <-chan string {
	return r.follow(gen, name, false)
}

func (r *tailRunner) follow(gen int, name string, activity bool) <-chan string {
	ch, stop := make(chan string, 64), make(chan struct{})
	go followLog(name, activity, ch, stop)
	var once sync.Once
	r.add(gen, func() { once.Do(func() { close(stop) }) })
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
