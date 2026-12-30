package zero

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellm"
)

// ADR 0105, the 403 fix (on llmPort): for every model route, the path the sandbox calls on
// the relay is exactly a path in the sandbox's egress rule on the relay's host
// and port, and the relay forwards that same route to the endpoint. The sandbox's
// opencode base URL is <prefix>/v1, so its /v1 calls are the prefix plus the route.
// On 2428749 the rule held the bare endpoint paths and every call got 403.
func TestSandboxURLRuleAndRelayRouteAgree(t *testing.T) {
	isolateHome(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}))
	defer up.Close()
	setPersonalLiteLLM(t, up.URL)
	s := &Sandbox{Name: "zero-a", Workspace: "a", State: t.TempDir(), LiteLLM: up.URL}

	base, err := s.modelBaseURL([]core.Model{{ID: "m"}})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != gateHost+":"+strconv.Itoa(llmPort) {
		t.Fatalf("sandbox URL host = %s, want the relay", u.Host)
	}
	prefix, err := modelPrefix(s)
	if err != nil {
		t.Fatal(err)
	}
	if u.Path != prefix+"/v1" {
		t.Fatalf("sandbox URL path = %s, want %s/v1", u.Path, prefix)
	}
	rules := ruleAllows(t, litellm.Policy(gateHost, llmPort, prefix, "zero-a-models", nil))
	key := modelKeyOf(t, s)

	for _, r := range litellm.Routes {
		call := prefix + r.Path
		if !rules[r.Method+" "+call] {
			t.Errorf("%s %s: not in the egress rule (403 at OpenShell)", r.Method, call)
		}
		if strings.HasPrefix(r.Path, "/v1/") && u.String()+strings.TrimPrefix(r.Path, "/v1") != base+strings.TrimPrefix(r.Path, "/v1") {
			t.Errorf("%s: sandbox base does not reach %s", r.Path, call)
		}
		req := httptest.NewRequest(r.Method, call, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		gateLLM(rec, req, &gateSession{name: s.Name, state: s.State}, "/llm"+strings.TrimPrefix(call, prefix))
		if rec.Code != http.StatusOK {
			t.Errorf("%s %s: the relay answered %d, want 200", r.Method, call, rec.Code)
		}
	}
}

// ruleAllows returns the "METHOD path" set of the rule's endpoint rules, and
// fails if the rule is not on the relay's host and port.
func ruleAllows(t *testing.T, pol map[string]any) map[string]bool {
	t.Helper()
	b, _ := json.Marshal(pol)
	var doc struct {
		Endpoints []struct {
			Host  string `json:"host"`
			Port  int    `json:"port"`
			Rules []struct {
				Allow struct {
					Method string `json:"method"`
					Path   string `json:"path"`
				} `json:"allow"`
			} `json:"rules"`
		} `json:"endpoints"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, e := range doc.Endpoints {
		if e.Host != gateHost || e.Port != llmPort {
			t.Fatalf("rule endpoint %s:%d is not the relay", e.Host, e.Port)
		}
		for _, r := range e.Rules {
			out[r.Allow.Method+" "+r.Allow.Path] = true
		}
	}
	return out
}

// modelKeyOf writes and returns the sandbox's own model key, as the relay checks it.
func modelKeyOf(t *testing.T, s *Sandbox) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.State, extKeyFile), []byte("sk-tie"), 0o600); err != nil {
		t.Fatal(err)
	}
	return "sk-tie"
}
