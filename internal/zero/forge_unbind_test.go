package zero

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// unbindFailRT fails the credential unbind with unbindErr; the rest is inert.
type unbindFailRT struct {
	core.Runtime
	unbindErr error
}

func (f unbindFailRT) DetachCredential(string, string) {}
func (f unbindFailRT) UnbindCredential(string) error   { return f.unbindErr }

// Item 2 (#552): an unbind that fails in the forge revoke path stops it and
// keeps the state for a retry. A recorded forge with no token and no pending
// mint needs no forge call, so the test does not touch glab.
func TestRevokeForgeReturnsUnbindFailure(t *testing.T) {
	isolateHome(t)
	state := t.TempDir()
	if err := os.WriteFile(filepath.Join(state, "forge"), []byte("gitlab"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: state, runtime: unbindFailRT{unbindErr: errors.New("provider delete failed")}}
	err := s.revokeForge()
	if err == nil || !strings.Contains(err.Error(), "provider delete failed") {
		t.Fatalf("revokeForge dropped the unbind failure: %v", err)
	}
}
