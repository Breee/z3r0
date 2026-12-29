// Package conformance holds the checks every ops.Operations store must pass.
package conformance

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/ops"
)

// Run checks the lifecycle, the answers and the errors of s. Each operation
// reaches a final state on its own; no test depends on another's timing.
func Run(t *testing.T, s ops.Operations) {
	t.Helper()
	wait := func(id, want string) ops.Operation {
		t.Helper()
		var op ops.Operation
		for i := 0; i < 400; i++ {
			if got, ok := s.Get(id); ok && got.State == want {
				return got
			}
			time.Sleep(5 * time.Millisecond)
		}
		op, _ = s.Get(id)
		t.Fatalf("operation %s is %s, never %s", id, op.State, want)
		return op
	}

	// Start returns the operation as it is now, running, with an ID.
	first := s.Start("ws-1", "up", func(_ func(string, []string) bool, out io.Writer) error {
		io.WriteString(out, "step one\nstep two\n")
		return nil
	})
	if first.ID == "" || first.State != ops.Running || first.Workspace != "ws-1" || first.Kind != "up" {
		t.Fatalf("Start: got %+v, want a running up of ws-1 with an ID", first)
	}
	done := wait(first.ID, ops.Succeeded)
	if len(done.Progress) != 2 || done.Progress[0] != "step one" || done.Progress[1] != "step two" {
		t.Fatalf("progress: got %q, want the two lines", done.Progress)
	}
	if done.Error != nil {
		t.Fatalf("succeeded operation has an error: %+v", done.Error)
	}

	// A failing work is failed with code "failed"; the message is cleaned.
	bad := s.Start("ws-1", "down", func(_ func(string, []string) bool, _ io.Writer) error {
		return errors.New("boom\x1b]0;evil\x07")
	})
	failed := wait(bad.ID, ops.Failed)
	if failed.Error == nil || failed.Error.Code != "failed" || strings.ContainsAny(failed.Error.Message, "\x1b\x07") {
		t.Fatalf("failed operation: got %+v, want code failed and a clean message", failed.Error)
	}

	// A widened stop waits for an answer. yes lets the work go on.
	yes := s.Start("ws-1", "up", func(ask func(string, []string) bool, out io.Writer) error {
		if !ask(ops.Widen, []string{"network example.com"}) {
			return errors.New("not confirmed")
		}
		io.WriteString(out, "applied\n")
		return nil
	})
	waiting := wait(yes.ID, ops.NeedsConfirmation)
	if waiting.Result == nil || waiting.Result.Kind != ops.Widen || len(waiting.Result.Lines) != 1 || waiting.Result.Lines[0] != "network example.com" {
		t.Fatalf("waiting operation: got result %+v, want the widen lines", waiting.Result)
	}
	if err := s.Confirm(yes.ID, true); err != nil {
		t.Fatalf("Confirm yes: %v", err)
	}
	wait(yes.ID, ops.Succeeded)

	// A no fails the stop.
	no := s.Start("ws-1", "up", func(ask func(string, []string) bool, _ io.Writer) error {
		if !ask(ops.Widen, []string{"x"}) {
			return errors.New("not confirmed")
		}
		return nil
	})
	wait(no.ID, ops.NeedsConfirmation)
	if err := s.Confirm(no.ID, false); err != nil {
		t.Fatalf("Confirm no: %v", err)
	}
	wait(no.ID, ops.Failed)

	// Only the first answer is taken; an answer to an unknown ID is ErrUnknown.
	again := s.Start("ws-1", "up", func(ask func(string, []string) bool, _ io.Writer) error {
		ask(ops.Widen, []string{"x"})
		return nil
	})
	wait(again.ID, ops.NeedsConfirmation)
	if err := s.Confirm(again.ID, true); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if err := s.Confirm(again.ID, true); !errors.Is(err, ops.ErrNotWaiting) {
		t.Fatalf("second answer: got %v, want ErrNotWaiting", err)
	}
	if err := s.Confirm("op-none", true); !errors.Is(err, ops.ErrUnknown) {
		t.Fatalf("unknown ID: got %v, want ErrUnknown", err)
	}
	if _, ok := s.Get("op-none"); ok {
		t.Fatal("Get of an unknown ID found an operation")
	}
	if err := s.Confirm(done.ID, true); !errors.Is(err, ops.ErrNotWaiting) {
		t.Fatalf("answer to a finished operation: got %v, want ErrNotWaiting", err)
	}
}
