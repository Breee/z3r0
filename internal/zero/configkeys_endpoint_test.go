package zero

import "testing"

// A key for an MCP server name is a personal command (ADR 0099); an invalid
// server name is refused. (The endpoint key command is gone: an endpoint signs
// in to its LiteLLM, ADR 0105.)
func TestMCPTokenKeyNames(t *testing.T) {
	for _, name := range []string{"mcp_tokens.gitlab", "mcp_tokens.github2"} {
		if _, ok := find(name); !ok {
			t.Errorf("find(%q) refused; a valid server name must be accepted", name)
		}
	}
	for _, name := range []string{"mcp_tokens.", "mcp_tokens.Bad_Name", "mcp_tokens.-leading"} {
		if _, ok := find(name); ok {
			t.Errorf("find(%q) accepted; want refused", name)
		}
	}
	if _, ok := find("provider_keys.openai"); ok {
		t.Error("provider_keys is accepted: the key is gone (ADR 0105)")
	}
}
