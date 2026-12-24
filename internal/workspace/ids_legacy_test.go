package workspace

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// The shape #244 wrote: a workspaces map plus a directories map.
func TestReadIDsAcceptsLegacyDirectories(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(core.StateRoot(), 0o700); err != nil {
		t.Fatal(err)
	}
	const file = `# Written by zero, not by hand (ADR 0077): the fixed ID of each workspace
version: 1
workspaces:
    alpha: z-387283932e0a
    beta: z-0c1d82c78061
directories:
    /home/user/projects/example: alpha
`
	if err := os.WriteFile(filepath.Join(core.StateRoot(), "workspaces.yaml"), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	ids, err := IDs()
	if err != nil {
		t.Fatalf("IDs() on legacy file: %v", err)
	}
	if ids["alpha"] != "z-387283932e0a" || ids["beta"] != "z-0c1d82c78061" || len(ids) != 2 {
		t.Fatalf("IDs() = %v", ids)
	}
}
