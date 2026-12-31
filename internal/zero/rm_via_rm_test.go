package zero

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// fakeRT is a runtime with no sandbox; the calls the Rm path makes are no-ops.
type fakeRT struct{ core.Runtime }

func (fakeRT) Exists(string) bool                           { return false }
func (fakeRT) UnbindCredential(string) error                { return nil }
func (fakeRT) CredentialBound(string) (bool, error)         { return false, nil }
func (fakeRT) DetachCredential(string, string)              {}
func (fakeRT) SetRule(string, string, map[string]any) error { return nil }

// Finding 4 (#537), through Rm itself: when the key cannot be revoked, zero rm
// fails and keeps the key on record. The revert (dropping the key to make the
// rm go on) must fail this test.
func TestRmKeepsTheKeyWhenItsRevokeFails(t *testing.T) {
	isolateHome(t)
	state := t.TempDir()
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: state, LiteLLM: "http://127.0.0.1:1", runtime: fakeRT{}}
	for name, body := range map[string]string{"models.key": "1", extKeyFile: "sk-live"} {
		if err := os.WriteFile(filepath.Join(state, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	err := s.Rm(io.Discard, true)
	if err == nil {
		t.Fatal("rm succeeded though the key was not revoked")
	}
	for _, f := range []string{"models.key", extKeyFile} {
		if _, serr := os.Stat(filepath.Join(state, f)); serr != nil {
			t.Errorf("%s dropped by a failed rm: %v", f, serr)
		}
	}
	if errors.Is(err, os.ErrNotExist) {
		t.Errorf("rm failed on a missing file, not the revoke: %v", err)
	}
}
