package zero

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellm"
)

// ADR 0105, blocker 1: the model rule and the MCP rule must not share a
// host:port. OpenShell rejects the pair (the model rule binds a credential, the
// MCP rule does not), so each relay has its own port from core/relayports.go.
func TestRelayPortsAreDistinct(t *testing.T) {
	seen := map[int]bool{}
	for _, p := range core.RelayPorts {
		if seen[p] {
			t.Fatalf("port %d is used by two relays", p)
		}
		seen[p] = true
	}
	if mcpPort == llmPort || llmPort == gatePort {
		t.Fatalf("mcp %d, llm %d, gate %d must differ", mcpPort, llmPort, gatePort)
	}
}

// The model rule is on the model port, and the MCP rule on the MCP port. A
// regression that puts the model rule back on the MCP port fails here.
func TestModelRuleIsOnTheModelPort(t *testing.T) {
	pol := ruleAllows(t, litellm.Policy(gateHost, llmPort, "/s/k/llm", "zero-a-models", nil))
	if len(pol) == 0 {
		t.Fatal("model rule has no paths")
	}
	if p := mcpRulePolicy()["endpoints"].([]map[string]any)[0]["port"]; p != mcpPort {
		t.Fatalf("MCP rule port %v, want %d", p, mcpPort)
	}
}

// The model listener serves only /s/<key>/llm paths; an MCP path on it is 404,
// and the MCP listener refuses the model paths (blocker 1: one job per port).
func TestListenersServeOnlyTheirOwnPaths(t *testing.T) {
	get := func(h http.HandlerFunc, path string) int {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest(http.MethodPost, path, nil))
		return rec.Code
	}
	if c := get(llmOnlyHandler, "/s/abc/mcp/gitlab"); c != http.StatusNotFound {
		t.Errorf("model listener answered an MCP path: %d", c)
	}
	if c := get(mcpOnlyHandler, "/s/abc/llm/v1/models"); c != http.StatusNotFound {
		t.Errorf("MCP listener answered a model path: %d", c)
	}
	rec := httptest.NewRecorder()
	llmOnlyHandler(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if strings.TrimSpace(rec.Body.String()) != serveGreeting {
		t.Errorf("model listener /healthz = %q, want zero-cp's greeting", rec.Body.String())
	}
}

// ADR 0105, blocker 2: /mcp is not a model route. A sandbox's model key must
// not reach LiteLLM's own MCP tools; MCP goes through the MCP relay and zero's
// grant only.
func TestNoMCPRouteInTheModelRoutes(t *testing.T) {
	for _, r := range litellm.Routes {
		if strings.Contains(r.Path, "mcp") {
			t.Fatalf("model route %s %s reaches LiteLLM's MCP", r.Method, r.Path)
		}
	}
}
