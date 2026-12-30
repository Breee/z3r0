package zero

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// TestFirstRunScreenGolden writes what the first-run screen shows for a
// workspace whose directory has a go.mod, to FIRST_GOLDEN when it is set. It
// is run before and after the screen moves to the API, and the two are compared.
func TestFirstRunScreenGolden(t *testing.T) {
	out := os.Getenv("FIRST_GOLDEN")
	if out == "" {
		t.Skip("FIRST_GOLDEN not set")
	}
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	startTestAPI(t)
	m, _ := detailHome(t)
	repo := m.ws["apps"].Directories[0]
	m.ws["apps"].Policy.Capabilities = nil
	m.ws["apps"].Policy.Network.Allow = nil
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := (&workspace.Config{Workspaces: map[string]*workspace.Workspace{
		"apps": {Directories: []string{repo}}}}).Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := firstRunRead("apps"); err != nil {
		t.Logf("firstRunRead: %v", err)
	}
	x := m.first(&wsRow{Name: "apps", Status: "none"}, "up")
	if x == nil {
		t.Fatal("no first run")
	}
	m.mode, m.fr = homeFirst, x
	if err := os.WriteFile(out, []byte(plainHome(m)), 0o644); err != nil {
		t.Fatal(err)
	}
}
