package zero

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/gate"
	"github.com/Breee/z3r0/internal/llmrelay"
	"github.com/Breee/z3r0/internal/workspace"
)

// The model relay (ADR 0105) is a route on the MCP listener: a sandbox calls
// /s/<gate key>/llm/... on host.openshell.internal and nothing else. The gate
// key names the sandbox; its own model key (models.external-key) is the only
// credential the relay forwards. The endpoint comes from the user's personal
// config (local.yaml) on the host, so the sandbox never gets the URL or a CA.

const llmPrefix = "llm/"

// llmRelayRoot is the sandbox's model relay root: http://<host>:<llmPort>/s/<key>/llm.
// The clients add their own API path (/v1 for OpenAI-style, none for Anthropic).
func llmRelayRoot(prefix string) string {
	return "http://" + gateHost + ":" + strconv.Itoa(llmPort) + prefix
}

// gateLLM answers one model-relay request for the sandbox gs. rest is the path
// after the key (/llm/...). A missing endpoint, key or route is refused.
func gateLLM(w http.ResponseWriter, r *http.Request, gs *gateSession, rest string) {
	if !strings.HasPrefix(rest, "/"+llmPrefix) {
		http.NotFound(w, r)
		return
	}
	endpoint := personalLiteLLM()
	if endpoint == "" {
		http.Error(w, "zero: no AI model service is set on this computer (zero config set --global litellm URL)", http.StatusServiceUnavailable)
		return
	}
	b, err := os.ReadFile(filepath.Join(gs.state, extKeyFile))
	key := strings.TrimSpace(string(b))
	if err != nil || key == "" {
		gateRecord(gs, gate.Update{Ref: "llm"}, "deny", "no model key for this sandbox")
		http.Error(w, "zero: this sandbox has no model key; run zero up", http.StatusUnauthorized)
		return
	}
	if err := core.CheckLiteLLMURL(endpoint); err != nil {
		http.Error(w, "zero: model relay: "+err.Error(), http.StatusInternalServerError)
		return
	}
	h, err := llmrelay.New(endpoint, key)
	if err != nil {
		http.Error(w, "zero: model relay: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// The relay sees the route on the endpoint: /v1/...
	r.URL.Path = "/" + strings.TrimPrefix(rest, "/"+llmPrefix)
	h.ServeHTTP(w, r)
}

// personalLiteLLM is the external LiteLLM's URL from local.yaml. A file that
// does not load names no endpoint (fail closed).
func personalLiteLLM() string {
	c, err := workspace.Load()
	if err != nil {
		return ""
	}
	return c.LiteLLM
}

// modelPrefix is the path the sandbox calls the relay on, before the route:
// /s/<gate key>/llm. The sandbox's URL and the egress rule both take it from
// here, so the rule's exact paths match the calls the sandbox makes (ADR 0105).
func modelPrefix(s *Sandbox) (string, error) {
	key, err := s.gateKey()
	if err != nil {
		return "", err
	}
	return "/s/" + key + "/" + strings.TrimSuffix(llmPrefix, "/"), nil
}
