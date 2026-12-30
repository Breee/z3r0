package zero

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/teamconfig"
	"github.com/Breee/z3r0/internal/workspace"
)

// A team config without a GitLab origin is local only (ADR 0089): a global
// setting is written there at once, with no merge request and no origin needed.
func TestConfigSetGlobalWithoutOriginWritesLocally(t *testing.T) {
	setupConfig(t, "workspaces:\n  app:\n    directories: [/src/app]\n", "")
	dir := teamconfig.Dir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	var out strings.Builder
	if err := ConfigCommand(&out, "", true, false, "set", []string{"providers", "github_copilot"}); err != nil {
		t.Fatalf("config set --global providers without origin: %v", err)
	}
	b, err := os.ReadFile(workspace.Path())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "github_copilot") {
		t.Errorf("team file not changed:\n%s", b)
	}
	if strings.Contains(out.String(), "merge request") {
		t.Errorf("no origin, yet a merge request was announced: %s", out.String())
	}
	if !strings.Contains(out.String(), "local only") {
		t.Errorf("message must say the change is local only: %s", out.String())
	}
}
