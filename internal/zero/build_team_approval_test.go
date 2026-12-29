package zero

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// build_approved in the team config is not an approval: a team edit that sets
// the Containerfile's hash must not let the build run without the user's yes
// (review of 5fa9af4, gap 3; ADR 0096).
func TestTeamBuildApprovedIsNoApproval(t *testing.T) {
	isolateHome(t)
	top := t.TempDir()
	file := filepath.Join(top, "Containerfile")
	if err := os.WriteFile(file, []byte("FROM x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sum, err := fileSHA256(file)
	if err != nil {
		t.Fatal(err)
	}
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Top: top,
		Build: &workspace.Build{Context: "."}, BuildApproved: sum}
	if err := s.checkBuildApproval(file); err == nil {
		t.Fatal("a team build_approved value passed the build without the user's yes")
	}
}
