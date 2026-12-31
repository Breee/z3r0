package zero

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// modelUnbindRT records the model credential unbind; unbindErr is the answer.
type modelUnbindRT struct {
	core.Runtime
	unbound   []string
	unbindErr error
}

func (f *modelUnbindRT) DetachCredential(string, string) {}
func (f *modelUnbindRT) UnbindCredential(id string) error {
	f.unbound = append(f.unbound, id)
	return f.unbindErr
}

// modelUnbindSandbox is a sandbox whose models.provider marker is set (as after
// `zero up` with a model provider), optionally with the marker absent.
func modelUnbindSandbox(t *testing.T, f *modelUnbindRT, marker bool) *Sandbox {
	t.Helper()
	isolateHome(t)
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), runtime: f}
	if marker {
		if err := os.WriteFile(filepath.Join(s.State, "models.provider"), []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// A binding that cannot be deleted stops the step and keeps its marker: the
// marker is the only record that the binding may still hold the model key.
func TestDropModelProviderKeepsMarkerWhenUnbindFails(t *testing.T) {
	f := &modelUnbindRT{unbindErr: errors.New("provider delete failed")}
	s := modelUnbindSandbox(t, f, true)
	if err := s.dropModelProvider(); err == nil {
		t.Fatal("unbind failure was swallowed")
	}
	if !core.FileExists(s.path("models.provider")) {
		t.Error("models.provider marker removed although the binding may still hold the key")
	}
}

// A successful unbind removes the marker, so a later retry is not needed.
func TestDropModelProviderRemovesMarkerOnSuccess(t *testing.T) {
	f := &modelUnbindRT{}
	s := modelUnbindSandbox(t, f, true)
	if err := s.dropModelProvider(); err != nil {
		t.Fatal(err)
	}
	if core.FileExists(s.path("models.provider")) {
		t.Error("models.provider marker kept after a successful unbind")
	}
}

// Nothing was ever bound (no marker): no unbind is attempted and no error.
func TestDropModelProviderNeverBoundIsNoop(t *testing.T) {
	f := &modelUnbindRT{unbindErr: errors.New("must not be reached")}
	s := modelUnbindSandbox(t, f, false)
	if err := s.dropModelProvider(); err != nil {
		t.Fatalf("never-bound model provider: %v", err)
	}
	if len(f.unbound) != 0 {
		t.Errorf("unbind attempted without a marker: %v", f.unbound)
	}
}
