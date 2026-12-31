package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// With the external LiteLLM set, a workspace without models must not get the
// Copilot-login hint: its agents do not use opencode's Copilot sign-in here.
// The hint for a sandbox that has no model sign-in is kept for the case with
// no LiteLLM.
func TestFinishHintFollowsLiteLLM(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), LiteLLM: "https://llm.example.com"}
	var b strings.Builder
	s.finishHints(&b)
	if strings.Contains(b.String(), "opencode auth login") {
		t.Errorf("Copilot hint printed with litellm set: %q", b.String())
	}
	s.LiteLLM = ""
	// install recorded opencode: the sign-in hint, not the install hint (#559).
	rec := filepath.Join(t.TempDir(), "paths")
	if err := os.WriteFile(rec, []byte("cli=/usr/bin/openshell\nopencode=/usr/bin/opencode\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	opencodePathsFile = rec
	b.Reset()
	s.finishHints(&b)
	if !strings.Contains(b.String(), "opencode auth login") {
		t.Errorf("no Copilot hint without litellm: %q", b.String())
	}
}
