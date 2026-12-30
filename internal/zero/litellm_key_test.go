package zero

import (
	"os"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// The LiteLLM endpoint is personal: `config set --global litellm URL` writes
// local.yaml and never the team config (ADR 0105; provider_keys does the same).
func TestLiteLLMKeyIsPersonalEvenWithGlobal(t *testing.T) {
	team := "workspaces:\n  app:\n    directories: [/src/app]\n"
	setupConfig(t, team, "")
	var out strings.Builder
	if err := ConfigCommand(&out, "", true, false, "set", []string{"litellm", "https://llm.example.com"}); err != nil {
		t.Fatalf("set --global litellm: %v", err)
	}
	b, _ := os.ReadFile(workspace.Path())
	if string(b) != team {
		t.Fatalf("team config changed for a personal key:\n%s", b)
	}
	local, _ := os.ReadFile(workspace.LocalPath())
	if !strings.Contains(string(local), "litellm: https://llm.example.com") {
		t.Fatalf("local.yaml does not hold the endpoint:\n%s", local)
	}
}
