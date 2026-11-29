package litellm

import "testing"

func TestValidMCPURL(t *testing.T) {
	for _, raw := range []string{
		"https://gitlab.example/api/v4/mcp",
		"https://gitlab.example:8443/mcp",
	} {
		if !validMCPURL(raw) {
			t.Errorf("validMCPURL(%q) = false", raw)
		}
	}
	for _, raw := range []string{
		"", "http://gitlab.example/api/v4/mcp", "https://user@gitlab.example/mcp",
		"https://gitlab.example/mcp?x=1", "https://gitlab.example/mcp#x",
		"https://a\"b/mcp", "https://bad_host/mcp", "https://gitlab.example/mcp?",
		"https://gitlab.example/mcp\u0085x", "https://gitlab.example/mcp\u2028x", "https://gitlab.example/mcp\tx",
	} {
		if validMCPURL(raw) {
			t.Errorf("validMCPURL(%q) = true", raw)
		}
	}
}
