package zero

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"
)

// The sandbox's model URL and egress rule name the host relay only (ADR 0105):
// no endpoint, no CA, nothing but host.openshell.internal and the relay port.
func TestSandboxModelRouteIsTheRelayOnly(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "zero-a", State: t.TempDir(), LiteLLM: "https://llm.example.com"}
	setPersonalLiteLLM(t, "https://llm.example.com")
	u, err := s.modelBaseURL([]core.Model{{ID: "m"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u, "http://"+gateHost+":") || strings.Contains(u, "llm.example") {
		t.Fatalf("model URL = %s, want the host relay", u)
	}
	if !strings.Contains(u, "/llm/v1") {
		t.Fatalf("model URL lacks the route: %s", u)
	}
}

// A sandbox asks the relay with its own key only. A request with no key, or a
// key that is not this sandbox's, reaches the endpoint with nothing.
func TestGateLLMNeedsTheSandboxKey(t *testing.T) {
	isolateHome(t)
	hit := 0
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit++ }))
	defer up.Close()
	// the personal endpoint in local.yaml
	state := t.TempDir()
	setPersonalLiteLLM(t, up.URL)
	gs := &gateSession{name: "zero-a", state: state}
	// no model key on record: refused before any upstream call
	req := httptest.NewRequest("GET", "/v1/models", nil)
	rec := httptest.NewRecorder()
	gateLLM(rec, req, gs, "/llm/v1/models")
	if rec.Code != http.StatusUnauthorized || hit != 0 {
		t.Fatalf("no key: code %d, upstream %d", rec.Code, hit)
	}
	if err := os.WriteFile(filepath.Join(state, extKeyFile), []byte("sk-mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest("GET", "/v1/models", nil)
	req.Header.Set("Authorization", "Bearer sk-other")
	rec = httptest.NewRecorder()
	gateLLM(rec, req, gs, "/llm/v1/models")
	if rec.Code != http.StatusUnauthorized || hit != 0 {
		t.Fatalf("another sandbox's key: code %d, upstream %d", rec.Code, hit)
	}
}

// Without the personal endpoint the relay refuses; it never guesses one.
func TestGateLLMNoEndpointNoAnswer(t *testing.T) {
	isolateHome(t)
	gs := &gateSession{name: "zero-a", state: t.TempDir()}
	rec := httptest.NewRecorder()
	gateLLM(rec, httptest.NewRequest("GET", "/v1/models", nil), gs, "/llm/v1/models")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code %d, want 503", rec.Code)
	}
}

// setPersonalLiteLLM writes the personal endpoint to local.yaml in the
// isolated state root (never the owner's file).
func setPersonalLiteLLM(t *testing.T, url string) {
	t.Helper()
	p := workspace.LocalPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("litellm: "+url+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
