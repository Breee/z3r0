package zero

import (
	"testing"

	"github.com/Breee/z3r0/internal/agent/copilot"
)

// A workspace with litellm and the host's Copilot login gets both (ADR 0108):
// the Copilot token is bound beside the model proxy's key, and nothing is
// refused for having the proxy.
func TestDefaultAllWorkspaceUsesProxy(t *testing.T) {
	s := &Sandbox{LiteLLM: "https://llm.example.com", ModelsAll: true}
	if !s.usesProxy() {
		t.Fatal("litellm with no models key must use the proxy")
	}
	if got := s.tokenTools(); got != nil {
		t.Fatalf("tokenTools = %v, want none through the proxy", got)
	}
	if none := (&Sandbox{ModelsNone: true, LiteLLM: "https://llm.example.com"}); none.usesProxy() {
		t.Fatal("models: [] must not use the proxy")
	}
}

// With litellm, the copilot-cli rule is cleared even for models: [] and the
// host Copilot login stays bound (ADR 0108): no unbind on up.
func TestLiteLLMKeepsCopilotLoginAndClearsCLIRule(t *testing.T) {
	f := &copilotRT{bound: true}
	s := copilotSandbox(t, f, "https://llm.example.com", false, "copilot-cli.rule")
	if err := s.syncCopilot(); err != nil {
		t.Fatal(err)
	}
	if len(f.cleared) != 1 || f.cleared[0] != copilot.Rule {
		t.Errorf("cleared rules %v, want [%s]", f.cleared, copilot.Rule)
	}
	if len(f.unbound) != 0 {
		t.Errorf("unbound %v: the Copilot login must stay with litellm", f.unbound)
	}
}
