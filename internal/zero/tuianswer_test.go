package zero

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// The start screen asks the first run on its own screen; a key press answers
// it and the answer reaches the server through the operation (ADR 0096). These
// run the real poll against the real socket; the sandbox work is faked.
func pressKey(m home, text string) home {
	n, _ := m.Update(tea.KeyPressMsg{Code: rune(text[0]), Text: text})
	return n.(home)
}

// startAndWaitQuestion starts up through the screen's poll and returns the
// screen once the first-run question is on it.
func startAndWaitQuestion(t *testing.T, name string) (home, *startProc) {
	t.Helper()
	m := home{w: 100, h: 40, mode: homeStart, st: newStartView(name)}
	p := &startProc{ch: make(chan tea.Msg, 64), done: make(chan struct{}), quit: make(chan struct{})}
	p.answer = make(chan bool, 1)
	m.sp = p
	go pollStart(p, 1, name, UpRequest{})
	deadline := time.After(10 * time.Second)
	for {
		select {
		case msg, ok := <-p.ch:
			if !ok {
				t.Fatal("the start ended before it asked")
			}
			if q, ok := msg.(startQuestion); ok {
				m.st = newStartView(name)
				s := m.st.update(q)
				m.st = &s
				if q.kind != "first_run" {
					t.Fatalf("question kind %q, want first_run", q.kind)
				}
				return m, p
			}
		case <-deadline:
			t.Fatal("no question in 10s")
		}
	}
}

func TestStartScreenAnswersNo(t *testing.T) {
	name, ups := startFirstRunServer(t)
	m, p := startAndWaitQuestion(t, name)
	m = pressKey(m, "n")
	if m.st.question != nil {
		t.Error("n left the question on the screen")
	}
	for range p.ch {
	}
	if *ups != 0 {
		t.Fatalf("sandbox up %d times after n", *ups)
	}
	if p := policyOf(t, name); len(p.Capabilities) != 0 {
		t.Errorf("n wrote a policy: %v", p.Capabilities)
	}
}

func TestStartScreenAnswersYes(t *testing.T) {
	name, ups := startFirstRunServer(t)
	m, p := startAndWaitQuestion(t, name)
	m = pressKey(m, "y")
	if m.st.question != nil {
		t.Error("y left the question on the screen")
	}
	var end error
	for msg := range p.ch {
		if e, ok := msg.(startExit); ok {
			end = e.err
		}
	}
	if end != nil {
		t.Fatalf("y: the start ended with %v", end)
	}
	if *ups != 1 {
		t.Fatalf("sandbox up %d times after y, want once", *ups)
	}
	if p := policyOf(t, name); len(p.Capabilities) == 0 {
		t.Error("y wrote no policy")
	}
}
