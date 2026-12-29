package zero

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// opAt starts an operation whose run is fn and returns its ID.
func opAt(t *testing.T, fn func(st *opState) error) string {
	t.Helper()
	st := &opState{op: Operation{ID: newOpID(), State: "running", Progress: []string{}}, kind: "up"}
	store.mu.Lock()
	store.m[st.op.ID] = st
	store.mu.Unlock()
	go func() { store.finish(st, "", fn(st)) }()
	return st.op.ID
}

func waitState(t *testing.T, id, want string) Operation {
	t.Helper()
	for i := 0; i < 200; i++ {
		store.mu.Lock()
		st := store.m[id]
		op := st.op
		store.mu.Unlock()
		if op.State == want {
			return op
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("operation %s never reached %s", id, want)
	return Operation{}
}

// TestOperationNeedsConfirmationNo: a widened policy stops the operation with
// the diff; no cancels it (the run fails with "not confirmed", nothing changed).
func TestOperationNeedsConfirmationNo(t *testing.T) {
	isolateHome(t)
	id := opAt(t, func(st *opState) error {
		if !store.ask(st, &needsConfirm{Widens: []string{"network evil.example"}}) {
			return errNotConfirmed
		}
		return nil
	})
	op := waitState(t, id, "needs_confirmation")
	if op.Result == nil || op.Result.Widens[0] != "network evil.example" {
		t.Fatalf("the stop carries no diff: %+v", op)
	}
	w := call(t, "POST", "/v1/operations/"+id+"/confirm", strings.NewReader(`{"answer":"no"}`), nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("answer no: %d %s", w.Code, w.Body.String())
	}
	op = waitState(t, id, "failed")
	if op.Error == nil || op.Error.Code != codeFailed {
		t.Fatalf("no did not fail the operation: %+v", op)
	}
}

// TestOperationNeedsConfirmationYes: yes lets the run go on to succeeded.
func TestOperationNeedsConfirmationYes(t *testing.T) {
	isolateHome(t)
	id := opAt(t, func(st *opState) error {
		if !store.ask(st, &needsConfirm{Widens: []string{"network evil.example"}}) {
			return errNotConfirmed
		}
		return nil
	})
	waitState(t, id, "needs_confirmation")
	if w := call(t, "POST", "/v1/operations/"+id+"/confirm", strings.NewReader(`{"answer":"yes"}`), nil); w.Code != http.StatusAccepted {
		t.Fatalf("answer yes: %d", w.Code)
	}
	waitState(t, id, "succeeded")
}

// TestOperationAnswerTimeoutIsNo: no answer in time cancels the wait as a no.
func TestOperationAnswerTimeoutIsNo(t *testing.T) {
	old := confirmTimeout
	confirmTimeout = 20 * time.Millisecond
	t.Cleanup(func() { confirmTimeout = old })
	isolateHome(t)
	st := &opState{op: Operation{ID: newOpID(), State: "running"}}
	if store.ask(st, &needsConfirm{Widens: []string{"x"}}) {
		t.Fatal("no answer was taken as yes")
	}
}

// TestOperationGetShape: GET /v1/operations/{id} answers the declared shape.
func TestOperationGetShape(t *testing.T) {
	isolateHome(t)
	id := opAt(t, func(st *opState) error { return nil })
	waitState(t, id, "succeeded")
	w := call(t, "GET", "/v1/operations/"+id, nil, nil)
	var op Operation
	if err := json.Unmarshal(w.Body.Bytes(), &op); err != nil || w.Code != 200 || op.ID != id || op.Progress == nil {
		t.Fatalf("operation: %d %s", w.Code, w.Body.String())
	}
}
