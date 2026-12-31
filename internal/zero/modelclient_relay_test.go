package zero

import (
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/agent/claude"
	"github.com/Breee/z3r0/internal/agent/copilot"
	"github.com/Breee/z3r0/internal/core"
)

// The clients in the sandbox (claude, copilot) must name the host relay, never
// the external LiteLLM endpoint: the endpoint's address is not the sandbox's to
// hold (ADR 0105). A regression that builds the URL from s.LiteLLM fails here.
func TestModelClientsUseTheRelayNotTheEndpoint(t *testing.T) {
	isolateHome(t)
	const endpoint = "https://llm.example.com"
	setPersonalLiteLLM(t, endpoint)
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), LiteLLM: endpoint}

	root, err := s.modelRelayRoot()
	if err != nil {
		t.Fatal(err)
	}
	base, err := s.modelBaseURL([]core.Model{{ID: "m"}})
	if err != nil {
		t.Fatal(err)
	}
	if base != root+"/v1" {
		t.Fatalf("opencode base %q is not the relay root %q + /v1", base, root)
	}
	if !strings.HasPrefix(root, "http://"+gateHost+":") {
		t.Fatalf("relay root %q is not the host relay", root)
	}

	cs := claude.Script(s.Dir, root, "LLM_API_KEY", []string{"--model", "m"})
	ps := copilot.ProxyScript(s.Dir, root+"/v1", "LLM_API_KEY", nil)
	for name, script := range map[string]string{"claude": cs, "copilot": ps} {
		if strings.Contains(script, endpoint) {
			t.Errorf("%s script names the endpoint: %s", name, script)
		}
		if !strings.Contains(script, root) {
			t.Errorf("%s script does not name the relay root %s: %s", name, root, script)
		}
	}
}
