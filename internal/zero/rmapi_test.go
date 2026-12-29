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
