package litellm

import (
	"encoding/json"
	"strings"
	"testing"
)

// ADR 0105: the sandbox may reach the external LiteLLM on its own host and
// port, never the bundled proxy's port. The rule and the opencode base URL
// follow the endpoint given to them.
func TestPolicyFollowsTheEndpoint(t *testing.T) {
	b, _ := json.Marshal(Policy("llm.example.com", 443, "zero-model-key", []string{"/usr/bin/curl"}))
	s := string(b)
	if !strings.Contains(s, `"host":"llm.example.com"`) || !strings.Contains(s, `"port":443`) {
		t.Errorf("egress rule not on the endpoint: %s", s)
	}
	if strings.Contains(s, "18096") || strings.Contains(s, "host.openshell.internal") {
		t.Errorf("egress rule still names the bundled proxy: %s", s)
	}
}

func TestOpencodeProviderFollowsTheEndpoint(t *testing.T) {
	p := OpencodeProvider(nil, "https://llm.example.com/v1")
	settings := p["settings"].(map[string]any)
	if got := settings["baseURL"]; got != "https://llm.example.com/v1" {
		t.Errorf("baseURL = %v, want the endpoint", got)
	}
}
