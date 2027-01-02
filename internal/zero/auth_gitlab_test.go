package zero

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/forge/gitlab"
)

// Partial failure: the forge sign-in is done, MCP is unavailable. The error
// says the forge part is done and names the command that finishes MCP.
func TestPartialMCPFailureNamesTheRetry(t *testing.T) {
	err := partialMCP("gitlab.example.test", errMCPUnavailable)
	for _, want := range []string{"forge sign-in is done", "MCP sign-in failed", "zero auth login gitlab --hostname gitlab.example.test"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("partial failure lacks %q: %v", want, err)
		}
	}
}

var errMCPUnavailable = &mcpErr{"MCP OAuth discovery: 404 Not Found"}

type mcpErr struct{ s string }

func (e *mcpErr) Error() string { return e.s }

// Status names the missing half, so a user sees which sign-in to finish.
func TestGitLabStatusNamesMissingMCP(t *testing.T) {
	var out bytes.Buffer
	// no glab and no MCP sign-in on the test host: both halves are reported.
	err := gitlabLogin{forge: gitlab.Forge{HostName: "gitlab.example.test"}}.Status()
	if err == nil || !strings.Contains(err.Error(), "MCP:") || !strings.Contains(err.Error(), "forge:") {
		t.Fatalf("status lacks both halves: %v (%s)", err, out.String())
	}
}
