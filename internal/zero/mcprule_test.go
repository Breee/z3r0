package zero

import "testing"

// The relay rule names the gate endpoint and no credential: the sandbox
// reaches the relay, and the upstream tokens stay on the host.
func TestMCPRuleIsGateOnly(t *testing.T) {
	r := mcpRulePolicy()
	eps := r["endpoints"].([]map[string]any)
	if len(eps) != 1 || eps[0]["host"] != gateHost || eps[0]["port"] != gatePort {
		t.Fatalf("rule must name only the gate endpoint: %v", eps)
	}
	if _, ok := eps[0]["credential_binding"]; ok {
		t.Fatal("relay rule must carry no credential binding")
	}
}
