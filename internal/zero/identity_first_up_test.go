package zero

import (
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/sandbox/openshell"
)

// fakeIdentityFirstUp stands in for openshell (sandbox id) and spire-server
// (no entries yet, entry create succeeds). It returns the state dir of one
// sandbox with the identity part on.
func fakeIdentityFirstUp(t *testing.T) *Sandbox {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))

	osBin := filepath.Join(dir, "openshell")
	os.WriteFile(osBin, []byte("#!/bin/sh\necho '{\"id\":\"sb-1\"}'\n"), 0o755)
	oldBin := openshell.Bin
	openshell.Bin = osBin
	t.Cleanup(func() { openshell.Bin = oldBin })

	spireBin := filepath.Join(dir, "spire-server")
	script := "#!/bin/sh\n" +
		"case \"$*\" in\n" +
		"  *'entry show'*) echo '{\"entries\":[]}' ;;\n" +
		"  *'entry create'*) echo '{\"results\":[{\"entry\":{\"id\":\"e-new\",\"spiffe_id\":{\"path\":\"/openshell/sandbox/sb-1\"}}}]}' ;;\n" +
		"esac\n"
	os.WriteFile(spireBin, []byte(script), 0o755)
	paths := filepath.Join(dir, "paths")
	os.WriteFile(paths, []byte("spire_server="+spireBin+"\ntrust_domain=example.org\n"), 0o600)
	oldPaths := identityPathsFile
	identityPathsFile = paths
	t.Cleanup(func() { identityPathsFile = oldPaths })

	// The agent certificate of the runtime, as install writes it.
	if err := os.MkdirAll(identityDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	crt := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("agent")})
	os.WriteFile(filepath.Join(identityDir(), "agent-"+core.DefaultRuntime+".crt"), crt, 0o600)

	identityOnMarker(t)
	s := &Sandbox{Name: "zero-s1", State: filepath.Join(core.StateRoot(), "zero-s1"), Runtime: core.DefaultRuntime}
	if err := s.ensureState(); err != nil {
		t.Fatal(err)
	}
	return s
}

// The first up with the identity part on registers the SPIRE entry. The
// sandbox must then hold identity.id and identity.entry, so that a token
// request finds the sandbox and is not refused.
func TestSyncIdentityFirstUpKeepsIdentityID(t *testing.T) {
	s := fakeIdentityFirstUp(t)
	if err := s.syncIdentity(); err != nil {
		t.Fatalf("first up: %v", err)
	}
	if got := s.read("identity.entry"); got != "e-new" {
		t.Fatalf("identity.entry = %q, want e-new", got)
	}
	if got := s.read("identity.id"); got != "sb-1" {
		t.Fatalf("identity.id = %q after the first up, want sb-1", got)
	}
}
