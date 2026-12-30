package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// waitState polls the store until the operation is in state want.
func waitState(t *testing.T, s Operations, id, want string) Operation {
	t.Helper()
	for i := 0; i < 400; i++ {
		if op, _ := s.Get(id); op.State == want {
			return op
		}
		time.Sleep(5 * time.Millisecond)
	}
	op, _ := s.Get(id)
	t.Fatalf("operation %s is %s, never %s", id, op.State, want)
	return Operation{}
}

// stopOn is work that asks once about widens and fails when the answer is no.
func stopOn(widens []string) Work {
	return func(ask func(string, []string) bool, out io.Writer) error {
		if !ask(Widen, widens) {
			return errors.New("not confirmed: nothing changed")
		}
		io.WriteString(out, "applied\n")
		return nil
	}
}

// TestNoFails: a no answer to a widened stop fails the operation; the diff is
// shown while it waits.
func TestNoFails(t *testing.T) {
	s := New()
	id := s.Start("w", "up", stopOn([]string{"network evil.example"})).ID
	op := waitState(t, s, id, NeedsConfirmation)
	if op.Result == nil || op.Result.Kind != Widen || op.Result.Lines[0] != "network evil.example" {
		t.Fatalf("the stop carries no diff: %+v", op)
	}
	if err := s.Confirm(id, false); err != nil {
		t.Fatal(err)
	}
	op = waitState(t, s, id, Failed)
	if op.Error == nil || op.Error.Code != "failed" {
		t.Fatalf("no did not fail: %+v", op)
	}
}

// TestYesSucceeds: a yes lets the work go on.
func TestYesSucceeds(t *testing.T) {
	s := New()
	id := s.Start("w", "up", stopOn([]string{"network evil.example"})).ID
	waitState(t, s, id, NeedsConfirmation)
	if err := s.Confirm(id, true); err != nil {
		t.Fatal(err)
	}
	op := waitState(t, s, id, Succeeded)
	if len(op.Progress) != 1 || op.Progress[0] != "applied" {
		t.Fatalf("progress: %v", op.Progress)
	}
}

// TestTimeoutIsNo: no answer in time is a no.
func TestTimeoutIsNo(t *testing.T) {
	old := Timeout
	Timeout = 20 * time.Millisecond
	t.Cleanup(func() { Timeout = old })
	s := New()
	id := s.Start("w", "up", stopOn([]string{"x"})).ID
	waitState(t, s, id, Failed)
}

// TestSecondAnswerRefused: only the first answer to a stop is taken.
func TestSecondAnswerRefused(t *testing.T) {
	s := New()
	id := s.Start("w", "up", stopOn([]string{"x"})).ID
	waitState(t, s, id, NeedsConfirmation)
	if err := s.Confirm(id, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Confirm(id, true); !errors.Is(err, ErrNotWaiting) {
		t.Fatalf("second answer: %v", err)
	}
	if err := s.Confirm("op-none", true); !errors.Is(err, ErrUnknown) {
		t.Fatalf("unknown: %v", err)
	}
}

// TestProgressIsCleaned: control bytes never reach a progress line.
func TestProgressIsCleaned(t *testing.T) {
	s := New()
	id := s.Start("w", "up", func(_ func(string, []string) bool, out io.Writer) error {
		io.WriteString(out, "a\x1b]0;evil\x07b\n")
		return nil
	}).ID
	op := waitState(t, s, id, Succeeded)
	if strings.ContainsAny(op.Progress[0], "\x1b\x07") {
		t.Fatalf("control bytes in progress: %q", op.Progress[0])
	}
}

// TestImportDirection: package ops knows nothing of the API or the workspace
// logic in package zero; zero depends on ops, never the other way round.
func TestImportDirection(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", "{{join .Imports \"\\n\"}}", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range strings.Fields(string(out)) {
		if strings.HasSuffix(imp, "/internal/zero") {
			t.Errorf("ops imports %s; the operation store must not depend on the API", imp)
		}
	}
	out, err = exec.Command("go", "list", "-f", "{{join .Imports \"\\n\"}}", "../zero").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "/internal/ops") {
		t.Error("the API (internal/zero) does not depend on ops")
	}
}

// TestFinishedOperationsExpire: a finished operation is kept for Retention,
// then dropped, so the store does not grow without limit. A running one is
// never dropped. Without the sweep in Start the finished one stays forever.
func TestFinishedOperationsExpire(t *testing.T) {
	old := Retention
	Retention = 20 * time.Millisecond
	t.Cleanup(func() { Retention = old })
	s := New()
	done := s.Start("w", "up", func(func(string, []string) bool, io.Writer) error { return nil }).ID
	waitState(t, s, done, Succeeded)
	time.Sleep(60 * time.Millisecond)
	// any new Start sweeps the expired ones
	s.Start("w", "up", func(func(string, []string) bool, io.Writer) error { return nil })
	if _, ok := s.Get(done); ok {
		t.Fatal("a finished operation was kept past Retention")
	}
	running := s.Start("w", "up", stopOn([]string{"x"})).ID
	waitState(t, s, running, NeedsConfirmation)
	time.Sleep(60 * time.Millisecond)
	s.Start("w", "up", func(func(string, []string) bool, io.Writer) error { return nil })
	if _, ok := s.Get(running); !ok {
		t.Fatal("a running operation was dropped")
	}
	_ = s.Confirm(running, false)
}

// TestSingleUseFailsFast: a second answer is refused at once and never blocks,
// even if the state guard were gone: the answer channel takes one value, and a
// send with no receiver is refused, not waited on. The guard is mutation-checked
// by TestSecondAnswerRefused; this pins the no-hang part with a deadline.
func TestSingleUseFailsFast(t *testing.T) {
	s := New()
	id := s.Start("w", "up", stopOn([]string{"x"})).ID
	waitState(t, s, id, NeedsConfirmation)
	if err := s.Confirm(id, true); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Confirm(id, true) }()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotWaiting) {
			t.Fatalf("second answer: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a second answer blocked: a single-use guard that is gone must fail, not hang")
	}
}

// TestYesAtTimeoutBoundaryIsKept: a yes given (202) just as the stop times out
// is taken, not dropped. The timeout branch sees the answer already sent and
// receives it; without expire's receive the work sees no and the yes is lost.
func TestYesAtTimeoutBoundaryIsKept(t *testing.T) {
	old := Timeout
	Timeout = 30 * time.Millisecond
	t.Cleanup(func() { Timeout = old })
	s := New().(*Store)
	st := &op{o: Operation{ID: "op-boundary", State: Running}}
	s.mu.Lock()
	s.m[st.o.ID] = st
	s.mu.Unlock()
	ch := make(chan bool, 1)
	s.mu.Lock()
	st.pending, st.answer = true, ch
	st.o.State = NeedsConfirmation
	s.mu.Unlock()
	// Confirm wins the race: it clears pending and sends yes before expire locks
	s.mu.Lock()
	st.pending = false
	s.mu.Unlock()
	ch <- true
	if got := s.expire(st, ch); !got {
		t.Fatal("a yes given at the timeout boundary was dropped")
	}
	// and a stop that nobody answered is still a no
	ch2 := make(chan bool, 1)
	s.mu.Lock()
	st.pending, st.answer = true, ch2
	s.mu.Unlock()
	if s.expire(st, ch2) {
		t.Fatal("an unanswered stop was a yes")
	}
	if st.o.State != Running || st.pending {
		t.Fatalf("expired stop not reset: %+v", st.o)
	}
}

// TestGetSweepsExpired: Get drops finished operations past Retention too, so a
// server that is only read never keeps them.
func TestGetSweepsExpired(t *testing.T) {
	old := Retention
	Retention = 20 * time.Millisecond
	t.Cleanup(func() { Retention = old })
	s := New()
	id := s.Start("w", "up", func(func(string, []string) bool, io.Writer) error { return nil }).ID
	waitState(t, s, id, Succeeded)
	time.Sleep(60 * time.Millisecond)
	if _, ok := s.Get(id); ok {
		t.Fatal("Get returned an operation past Retention")
	}
	if _, ok := s.Get(id); ok {
		t.Fatal("expired operation came back")
	}
}

// TestProgressIsBounded: a line that never ends is cut at maxLineBytes, and the
// number of lines is capped; the operation's memory does not grow without limit.
func TestProgressIsBounded(t *testing.T) {
	s := New()
	id := s.Start("w", "up", func(_ func(string, []string) bool, out io.Writer) error {
		io.WriteString(out, strings.Repeat("x", 10*maxLineBytes)) // no newline
		for i := 0; i < maxProgressLines+50; i++ {
			io.WriteString(out, "line\n")
		}
		return nil
	}).ID
	op := waitState(t, s, id, Succeeded)
	if len(op.Progress) > maxProgressLines+1 {
		t.Fatalf("%d progress lines kept, cap is %d", len(op.Progress), maxProgressLines)
	}
	for _, l := range op.Progress {
		if len(l) > maxLineBytes {
			t.Fatalf("a progress line of %d bytes was kept; cap %d", len(l), maxLineBytes)
		}
	}
}

// TestResultIsLastLinePastCap: the result is the last line the work wrote,
// also when more lines than maxProgressLines were written.
func TestResultIsLastLinePastCap(t *testing.T) {
	s := New()
	id := s.Start("w", "up", func(_ func(string, []string) bool, out io.Writer) error {
		for i := 1; i <= maxProgressLines+500; i++ {
			fmt.Fprintf(out, "line %d\n", i)
		}
		io.WriteString(out, "final result\n")
		return nil
	}).ID
	op := waitState(t, s, id, Succeeded)
	if op.Result == nil || op.Result.Text != "final result" {
		t.Fatalf("result = %+v, want the last line %q", op.Result, "final result")
	}
}

// waitApprovals waits until the operation has n approval records.
func waitApprovals(t *testing.T, s Operations, id string, n int) Operation {
	t.Helper()
	for i := 0; i < 400; i++ {
		if op, _ := s.Get(id); len(op.Approvals) >= n {
			return op
		}
		time.Sleep(5 * time.Millisecond)
	}
	op, _ := s.Get(id)
	t.Fatalf("operation %s has %d approvals, want %d", id, len(op.Approvals), n)
	return Operation{}
}

// TestApprovalRecordYes: a yes is recorded with the question, the answer, how
// it was given, and a hash of the lines shown.
func TestApprovalRecordYes(t *testing.T) {
	s := New()
	lines := []string{"network example.com"}
	id := s.Start("ws-1", "up", func(ask func(string, []string) bool, out io.Writer) error {
		ask(Widen, lines)
		return nil
	}).ID
	waitState(t, s, id, NeedsConfirmation)
	if err := s.Confirm(id, true); err != nil {
		t.Fatal(err)
	}
	op := waitApprovals(t, s, id, 1)
	a := op.Approvals[0]
	if a.Kind != Widen || a.Answer != "yes" || a.By != ByAnswered || a.At.IsZero() {
		t.Fatalf("record %+v, want a yes answered by the client", a)
	}
	if a.Shown != shownHash(lines) || a.Shown == "" {
		t.Fatalf("shown hash %q, want the hash of the lines shown", a.Shown)
	}
}

// TestApprovalRecordTimeoutIsNo: no answer in time is recorded as a no by timeout.
func TestApprovalRecordTimeoutIsNo(t *testing.T) {
	old := Timeout
	Timeout = 20 * time.Millisecond
	defer func() { Timeout = old }()
	s := New()
	id := s.Start("ws-1", "up", func(ask func(string, []string) bool, out io.Writer) error {
		ask(Rm, []string{"unpushed work"})
		return nil
	}).ID
	op := waitApprovals(t, s, id, 1)
	a := op.Approvals[0]
	if a.Answer != "no" || a.By != ByTimeout || a.Kind != Rm {
		t.Fatalf("record %+v, want a no by timeout (default No)", a)
	}
}

// TestNewOperationHasNoApprovalsArray: a new operation answers approvals as
// [] (the schema is an array), not null.
func TestNewOperationHasNoApprovalsArray(t *testing.T) {
	s := New()
	op := s.Start("ws-1", "up", func(ask func(string, []string) bool, out io.Writer) error { return nil })
	b, err := json.Marshal(op)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"approvals":[]`) {
		t.Fatalf("approvals is not an array: %s", b)
	}
}
