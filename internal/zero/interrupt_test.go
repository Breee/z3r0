package zero

import (
	"syscall"
	"testing"
	"time"
)

// Item 7 (#402): Ctrl-C while a question is open answers it no. The ask blocks
// (a terminal that never answers); the interrupt must return false.
func TestInterruptAnswersQuestionNo(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	ask := func(Operation) bool { <-block; return true }
	done := make(chan bool, 1)
	go func() { done <- askInterruptible(Operation{ID: "op"}, ask) }()
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	select {
	case yes := <-done:
		if yes {
			t.Fatal("an interrupted question was answered yes")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ctrl-C did not end the question")
	}
}

// A question answered before Ctrl-C keeps its answer.
func TestAnsweredQuestionKeepsAnswer(t *testing.T) {
	if !askInterruptible(Operation{ID: "op"}, func(Operation) bool { return true }) {
		t.Fatal("a yes was lost")
	}
}
