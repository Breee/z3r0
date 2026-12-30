package zero

import (
	tea "charm.land/bubbletea/v2"
	"io"
	"testing"
	"time"
)

// A first run that is confirmed can be followed at once by a widen stop (a
// directory the policy did not have). The screen must show that question too:
// the server waits for it and gives no answer on its own (ADR 0096).
func TestStartScreenAsksWidenAfterFirstRun(t *testing.T) {
	name, ups := startFirstRunServer(t)
	// the first sandbox up asks to widen the policy by one directory, then succeeds
	calls := 0
	prev := sandboxUp
	sandboxUp = func(s *Sandbox, out io.Writer) (int, error) {
		calls++
		if calls == 1 {
			return 0, &needsConfirm{Widens: []string{"directory /tmp/ft"}, ShownHash: "a", FromHash: "b"}
		}
		return prev(s, out)
	}
	t.Cleanup(func() { sandboxUp = prev })

	m, p := startAndWaitQuestion(t, name)
	m = pressKey(m, "y")

	var kinds []string
	deadline := time.After(10 * time.Second)
	for {
		select {
		case msg, ok := <-p.ch:
			if !ok {
				t.Fatalf("the start ended; questions shown: %v", kinds)
			}
			if q, ok := msg.(startQuestion); ok {
				kinds = append(kinds, q.kind)
				if q.kind == "widen" {
					m.st = startUpdate(m.st, q)
					if m.st.question == nil {
						t.Fatal("widen question not on the screen")
					}
					m = pressKey(m, "n")
					for range p.ch {
					}
					if *ups != 0 {
						t.Fatalf("sandbox up %d times after n", *ups)
					}
					return
				}
			}
		case <-deadline:
			t.Fatalf("no widen question in 10s; questions shown: %v", kinds)
		}
	}
}

// A key pressed before any question is on the screen is not an answer: the
// start view has no question to take it, so y does nothing and the question
// that comes later is still asked and still defaults to no.
func TestStartKeyBeforeQuestionIsNoAnswer(t *testing.T) {
	name, ups := startFirstRunServer(t)
	m := home{w: 100, h: 40, mode: homeStart, st: newStartView(name)}
	p := &startProc{ch: make(chan tea.Msg, 64), done: make(chan struct{}), quit: make(chan struct{})}
	p.answer = make(chan bool, 1)
	m.sp = p
	// y before the poll has started: nothing to answer
	m = pressKey(m, "y")
	if len(p.answer) != 0 {
		t.Fatal("y before a question was taken as an answer")
	}
	go pollStart(p, 1, name, UpRequest{})
	deadline := time.After(10 * time.Second)
	for {
		select {
		case msg, ok := <-p.ch:
			if !ok {
				t.Fatal("the start ended before it asked")
			}
			if q, ok := msg.(startQuestion); ok {
				if q.kind != "first_run" {
					t.Fatalf("question kind %q", q.kind)
				}
				m.st = startUpdate(m.st, q)
				// a key that is not y or n does not answer either
				m = pressKey(m, "x")
				if len(p.answer) != 0 {
					t.Fatal("x took as an answer")
				}
				m = pressKey(m, "n")
				for range p.ch {
				}
				if *ups != 0 {
					t.Fatalf("sandbox up %d times", *ups)
				}
				return
			}
		case <-deadline:
			t.Fatal("no question in 10s")
		}
	}
}
