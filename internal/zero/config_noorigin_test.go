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
	if err := ConfigCommand(&out, "", true, false, "set", []string{"litellm", "https://llm.example.com"}); err != nil {
		t.Fatalf("config set --global litellm without origin: %v", err)
	}
	b, err := os.ReadFile(workspace.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "llm.example.com") {
		t.Errorf("litellm is personal, yet the team file got it:\n%s", b)
	}
	local, _ := os.ReadFile(workspace.LocalPath())
	if !strings.Contains(string(local), "llm.example.com") {
		t.Errorf("litellm not written to local.yaml:\n%s", local)
	}
	if strings.Contains(out.String(), "merge request") {
		t.Errorf("no origin, yet a merge request was announced: %s", out.String())
	}
	if !strings.Contains(out.String(), "personal") {
		t.Errorf("message must say the litellm change is personal: %s", out.String())
	}
}
