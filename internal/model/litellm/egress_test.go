package litellm

import (
	"encoding/json"
	"strings"
	"testing"
)

// ADR 0105: the sandbox's egress rule names the relay's host and port and the
// per-sandbox path prefix, and its paths are exactly the relay's routes. The
// test ties the rule to RoutePaths, which the relay uses too.
func TestPolicyPathsAreTheRelayRoutes(t *testing.T) {
	const prefix = "/s/abc/llm"
	b, _ := json.Marshal(Policy("host.openshell.internal", 18097, prefix, "zero-model-key", []string{"/usr/bin/curl"}))
	s := string(b)
	if !strings.Contains(s, `"host":"host.openshell.internal"`) || !strings.Contains(s, `"port":18097`) {
		t.Errorf("egress rule not on the relay: %s", s)
	}
	for _, r := range RoutePaths(prefix) {
		if !strings.Contains(s, `"path":"`+r.Path+`"`) {
			t.Errorf("rule lacks the exact path %s: %s", r.Path, s)
		}
	}
	if strings.Contains(s, "**") || strings.Contains(s, "*") {
		t.Errorf("rule has a glob wider than the routes: %s", s)
	}
}

// The egress rule's paths are the routes with the per-sandbox prefix; a route
// the relay refuses is not in the rule either.
func TestRoutePathsAreExact(t *testing.T) {
	ps := RoutePaths("/s/k/llm")
	if len(ps) != len(Routes) {
		t.Fatalf("%d paths for %d routes", len(ps), len(Routes))
	}
	for i, r := range ps {
		if r.Method != Routes[i].Method || r.Path != "/s/k/llm"+Routes[i].Path {
			t.Errorf("path %d = %s %s", i, r.Method, r.Path)
		}
	}
}

func TestOpencodeProviderFollowsTheEndpoint(t *testing.T) {
	p := OpencodeProvider(nil, "https://llm.example.com/v1")
	settings := p["settings"].(map[string]any)
	if got := settings["baseURL"]; got != "https://llm.example.com/v1" {
		t.Errorf("baseURL = %v, want the endpoint", got)
	}
}
