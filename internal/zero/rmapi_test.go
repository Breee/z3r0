package zero

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/ops"
)

// zero -w NAME workspace rm of a workspace with a sandbox is the rm operation of the
// API (ADR 0096): with no zero-cp the command says so and keeps the workspace.
func TestWorkspaceRmNeedsServer(t *testing.T) {
	name, _ := startFirstRunServer(t)
	// the server of startFirstRunServer is the only listener: take it away
	sock, err := SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	stopServer(t, sock)
	var out strings.Builder
	err = Workspace(&out, name, []string{"rm", "-y"})
	if err == nil || !strings.Contains(err.Error(), "zero-cp is not running") {
		t.Fatalf("no server: %v", err)
	}
	if c, _ := loadConfig(); c.Workspaces[name] == nil {
		t.Error("the workspace was removed with no server")
	}
}

// The unpushed summary is printed once. The API's rm (yes=true) is answered
// by the client before the operation starts, so the server does not print it
// again; the in-process rm (yes=false) prints it before its own question.
func TestRmPrintsUnpushedOnce(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-test", State: t.TempDir()}
	var api strings.Builder
	_ = s.Rm(&api, true)
	if strings.Contains(api.String(), "unpushed:") {
		t.Errorf("API rm printed the unpushed summary again: %q", api.String())
	}
	var in strings.Builder
	_ = s.Rm(&in, false) // no answer on stdin: refused after the summary
	if n := strings.Count(in.String(), "unpushed:"); n != 1 {
		t.Errorf("in-process rm printed the summary %d times, want 1: %q", n, in.String())
	}
}

// TestAPIRmNeedsConfirmation: the server's rm does not delete on its own. It
// stops in needs_confirmation with what only the sandbox holds (the unpushed
// summary) and deletes only after a yes. Without the question in the rm
// operation the sandbox is gone at once, and this test fails.
func TestAPIRmNeedsConfirmation(t *testing.T) {
	name, _ := startFirstRunServer(t)
	deleted := 0
	oldRm := rmSandbox
	rmSandbox = func(s *Sandbox, out io.Writer) error { deleted++; return nil }
	t.Cleanup(func() { rmSandbox = oldRm })

	op, err := startOp("rm", name, nil)
	if err != nil {
		t.Fatal(err)
	}
	var cur Operation
	for i := 0; i < 400; i++ {
		cur, _ = pollOp(op.ID)
		if cur.State == "needs_confirmation" || cur.State == "succeeded" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if cur.State != "needs_confirmation" {
		t.Fatalf("rm did not stop for the user's answer: %s", cur.State)
	}
	if cur.Result == nil || cur.Result.Kind != ops.Rm || len(cur.Result.Lines) == 0 {
		t.Fatalf("the question shows no unpushed summary: %+v", cur.Result)
	}
	if deleted != 0 {
		t.Fatal("the sandbox was deleted before the answer")
	}
	if err := answerOp(op.ID, true); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 400; i++ {
		if cur, _ = pollOp(op.ID); cur.State == "succeeded" || cur.State == "failed" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if deleted != 1 || cur.State != "succeeded" {
		t.Fatalf("after yes: deleted %d, state %s", deleted, cur.State)
	}
}
