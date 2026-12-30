package zero

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The relay rule names the gate endpoint and no credential: the sandbox
// reaches the relay, and the upstream tokens stay on the host.
func TestMCPRuleIsGateOnly(t *testing.T) {
	r := mcpRulePolicy()
	eps := r["endpoints"].([]map[string]any)
	if len(eps) != 1 || eps[0]["host"] != gateHost || eps[0]["port"] != mcpPort {
		t.Fatalf("rule must name only the relay endpoint: %v", eps)
	}
	if _, ok := eps[0]["credential_binding"]; ok {
		t.Fatal("relay rule must carry no credential binding")
	}
}

// #468: the relay and the forge never share a host:port. The forge binds its
// credential to gatePort; the relay's rule must not name that endpoint.
func TestMCPRuleAndForgeRuleDoNotOverlap(t *testing.T) {
	if mcpPort == gatePort {
		t.Fatal("the MCP relay must have its own port, not the forge's gate port")
	}
	r := mcpRulePolicy()
	for _, e := range r["endpoints"].([]map[string]any) {
		if e["port"] == gatePort {
			t.Fatal("relay rule names the gate port the forge credential is bound to")
		}
	}
}

// The relay's listener serves MCP paths only: no forge token endpoint, no git.
func TestMCPOnlyHandlerRefusesForgePaths(t *testing.T) {
	for _, p := range []string{"/token/forge", "/token", "/s/0123/g/p.git/info/refs", "/s/0123/other"} {
		w := httptest.NewRecorder()
		mcpOnlyHandler(w, httptest.NewRequest("POST", p, nil))
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s on the MCP listener: got %d, want 404", p, w.Code)
		}
	}
	// Traversal into the forge paths stays on the MCP branch: an unknown key
	// is refused (403), and no forge token or git answer comes back.
	for _, p := range []string{"/s/0123/mcp/../../token/forge", "/s/0123/mcp/..%2f..%2ftoken%2fforge", "/s/0123/mcp/../g/p.git/info/refs"} {
		w := httptest.NewRecorder()
		mcpOnlyHandler(w, httptest.NewRequest("POST", p, nil))
		if w.Code == http.StatusOK || w.Code == http.StatusNotFound {
			t.Fatalf("%s on the MCP listener: got %d, want a refusal", p, w.Code)
		}
	}
}
