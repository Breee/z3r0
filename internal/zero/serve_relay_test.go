package zero

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The relay's port answers /healthz with zero-cp's greeting: doctor's relay
// check (mcpRelayProblem) must pass on a healthy zero-cp (#468 follow-up).
func TestMCPRelayAnswersHealthz(t *testing.T) {
	rec := httptest.NewRecorder()
	mcpOnlyHandler(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != serveGreeting {
		t.Fatalf("relay /healthz: code %d body %q, want 200 %q", rec.Code, rec.Body.String(), serveGreeting)
	}
	// other paths outside /s/<key>/mcp stay refused
	rec = httptest.NewRecorder()
	mcpOnlyHandler(rec, httptest.NewRequest(http.MethodGet, "/token/forge", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("relay /token/forge: code %d, want 404", rec.Code)
	}
}
