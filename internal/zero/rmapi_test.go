package zero

import (
	"strings"
	"testing"
)

// zero workspace rm of a workspace with a sandbox is the rm operation of the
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
	err = Workspace(&out, "", []string{"rm", "-y", name})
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
