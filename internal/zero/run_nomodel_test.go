package zero

import (
	"bytes"
	"strings"
	"testing"
)

// A workspace with models: [] has no model. zero run must refuse before it
// touches the sandbox, instead of letting opencode run its own free model of
// opencode.ai (the proxy's models are the only ones a sandbox may use, ADR 0105).
func TestRunRefusesWithoutAModelUnderLiteLLM(t *testing.T) {
	isolateHome(t)
	setPersonalLiteLLM(t, "https://llm.example.com")
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), LiteLLM: "https://llm.example.com"}
	err := s.Run(&bytes.Buffer{}, []string{"hello"})
	if err == nil || !strings.Contains(err.Error(), "has no model") {
		t.Fatalf("zero run without a model: err = %v; want a refusal that names the missing model", err)
	}
}
