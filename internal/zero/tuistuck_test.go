package zero

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Breee/z3r0/internal/ops"
)

// The server stops waiting for an answer after its own timeout and the stop
// becomes a no. The screen must follow that, not wait for a key forever.
func TestStartEndsWhenServerStopExpires(t *testing.T) {
	f := newFakeCP(t, Operation{ID: "op-1", State: "needs_confirmation", Result: &Result{Kind: "widen", Lines: []string{"x"}}})
	oldStart, oldImg := startFn, prepareImageFn
	startFn = func(string, string, any) (Operation, error) {
		return Operation{ID: "op-1", State: "needs_confirmation", Result: &Result{Kind: "widen", Lines: []string{"x"}}}, nil
	}
	prepareImageFn = func(string) (string, error) { return "", nil }
	defer func() { startFn, prepareImageFn = oldStart, oldImg }()

	p := &startProc{ch: make(chan tea.Msg, 64), done: make(chan struct{}), quit: make(chan struct{})}
	p.answer = make(chan bool, 1)
	go pollStart(p, 1, "app", UpRequest{Policy: nil})
	go func() {
		time.Sleep(1500 * time.Millisecond)
		f.mu.Lock()
		f.op = Operation{ID: "op-1", State: "failed", Error: &ops.Error{Code: "failed", Message: "not confirmed: nothing changed"}}
		f.mu.Unlock()
	}()
	deadline := time.After(10 * time.Second)
	var end error
	ended := false
	for !ended {
		select {
		case msg, ok := <-p.ch:
			if !ok {
				ended = true
				break
			}
			if e, ok := msg.(startExit); ok {
				end, ended = e.err, true
			}
		case <-deadline:
			t.Fatal("the screen waits for a key after the server stopped waiting")
		}
	}
	if end == nil {
		t.Fatal("want the failure of the expired stop, got success")
	}
}
