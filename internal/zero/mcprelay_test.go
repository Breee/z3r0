package zero

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/policy"

	"go.yaml.in/yaml/v3"
)

// relayFixture is a sandbox whose approved policy grants one MCP server with
// one tool, and an upstream that records what reached it.
func relayFixture(t *testing.T, tools []string) (key string, upstreamHits *[]string, auth *string) {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("ZERO_TEST_MCP_TOKEN", "HOST-SECRET")
	var hits []string
	var got string
	// policy.Parse requires https for an MCP URL, so the fixture upstream is a
	// name under https; no request leaves the test host (the test server
	// listens on loopback and the relay's client is not reached for the
	// refusal cases).
	up := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		hits = append(hits, string(b))
		got = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"get_project"},{"name":"delete_project"}]}}`)
	}))
	t.Cleanup(up.Close)
	dir := filepath.Join(core.StateRoot(), "zero-team")
	os.MkdirAll(dir, 0o700)
	key = strings.Repeat("cd", 16)
	os.WriteFile(filepath.Join(dir, "gate.key"), []byte(key), 0o600)
	os.WriteFile(filepath.Join(dir, "forge"), []byte("gitlab"), 0o600)
	os.WriteFile(filepath.Join(dir, "forge.path"), []byte("g/api\n"), 0o600)
	p := &policy.Policy{
		Capabilities: policy.DefaultCaps,
		MCPServers:   []core.MCPServer{{Name: "gitlab", URL: up.URL, TokenEnv: "ZERO_TEST_MCP_TOKEN", Tools: tools}},
	}
	b, _ := yaml.Marshal(p)
	os.WriteFile(filepath.Join(dir, "policy.approved"), b, 0o600)
	return key, &hits, &got
}

func relayCall(key, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/s/"+key+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	gateHandler(w, req)
	return w
}

const toolCall = `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_project"}}`

// The approved policy grants the server with its tools: the grant is read
// from policy.approved for this sandbox only. The upstream call itself is
// covered by the mcprelay package tests and the live run (not here: the test
// upstream is TLS on loopback and the relay client is not replaceable).
func TestRelayGrantsReadFromApprovedPolicy(t *testing.T) {
	key, _, _ := relayFixture(t, []string{"get_project"})
	gs := gateLookup(key)
	if gs == nil {
		t.Fatal("sandbox not found by its gate key")
	}
	ms := approvedMCPServers(gs.state)
	if len(ms) != 1 || ms[0].Name != "gitlab" || len(ms[0].Tools) != 1 || ms[0].Tools[0] != "get_project" {
		t.Errorf("approved grants = %+v; want gitlab with get_project", ms)
	}
}

// A tool outside the approved grant is refused and never reaches the upstream.
func TestRelayUngrantedToolRefused(t *testing.T) {
	key, hits, _ := relayFixture(t, []string{"get_project"})
	w := relayCall(key, "/mcp/gitlab", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delete_project"}}`)
	if w.Code != http.StatusForbidden || len(*hits) != 0 {
		t.Errorf("ungranted tool: status %d, upstream hits %d", w.Code, len(*hits))
	}
}

// A server the approved policy does not name is refused: no upstream call.
func TestRelayUnknownServerRefused(t *testing.T) {
	key, hits, _ := relayFixture(t, []string{"get_project"})
	w := relayCall(key, "/mcp/other", toolCall)
	if w.Code != http.StatusForbidden || len(*hits) != 0 {
		t.Errorf("unknown server: status %d, upstream hits %d", w.Code, len(*hits))
	}
}

// Without the gate key the relay answers nothing: a removed or unknown
// sandbox gets no MCP route.
func TestRelayNeedsGateKey(t *testing.T) {
	_, hits, _ := relayFixture(t, []string{"get_project"})
	w := relayCall(strings.Repeat("ef", 16), "/mcp/gitlab", toolCall)
	if w.Code == http.StatusOK || len(*hits) != 0 {
		t.Errorf("unknown key: status %d, upstream hits %d", w.Code, len(*hits))
	}
}

// A policy whose token variable is unset grants nothing (fail closed).
func TestRelayUnsetHostTokenRefused(t *testing.T) {
	key, hits, _ := relayFixture(t, []string{"get_project"})
	t.Setenv("ZERO_TEST_MCP_TOKEN", "")
	w := relayCall(key, "/mcp/gitlab", toolCall)
	if w.Code != http.StatusForbidden || len(*hits) != 0 {
		t.Errorf("unset token: status %d, upstream hits %d", w.Code, len(*hits))
	}
}

// The sandbox's agent config is built from relayServers: each granted server
// is named by its relay URL, and the config holds neither the upstream URL nor
// any token.
func TestRelayConfigHoldsNoUpstreamOrToken(t *testing.T) {
	key, _, _ := relayFixture(t, []string{"get_project"})
	s := &Sandbox{State: filepath.Join(core.StateRoot(), "zero-team")}
	relay, err := s.relayServers()
	if err != nil || len(relay) != 1 {
		t.Fatalf("relayServers = %v, %v; want one granted server", relay, err)
	}
	if !strings.Contains(relay[0].URL, "/s/"+key+"/mcp/gitlab") {
		t.Errorf("relay URL %q lacks the gate key route", relay[0].URL)
	}
	got := guidanceConfig(nil, nil, nil, "", "https://llm.example.com/v1", false, relay)
	if !strings.Contains(got, "/s/"+key+"/mcp/gitlab") {
		t.Errorf("config lacks relay URL: %s", got)
	}
	// The fixture's upstream is the only https URL besides the config's schema;
	// it must not appear, and neither may the token or an auth header.
	if strings.Contains(got, "HOST-SECRET") || strings.Contains(got, "127.0.0.1") || strings.Contains(got, "Authorization") {
		t.Errorf("config leaks upstream or token: %s", got)
	}
}

// An MCP-only workspace has no forge and no repo (no forge.path): its gate key
// still finds the sandbox, so the relay answers it. Its git path is refused.
func TestRelayMCPOnlySandboxFound(t *testing.T) {
	key, _, _ := relayFixture(t, []string{"get_project"})
	dir := filepath.Join(core.StateRoot(), "zero-team")
	os.Remove(filepath.Join(dir, "forge"))
	os.Remove(filepath.Join(dir, "forge.path"))
	if gs := gateLookup(key); gs == nil {
		t.Fatal("MCP-only sandbox not found by its gate key")
	}
	w := relayCall(key, "/mcp/gitlab", toolCall)
	if w.Code == http.StatusNotFound || strings.Contains(w.Body.String(), "unknown sandbox") {
		t.Fatalf("relay did not answer the MCP-only sandbox: %d %s", w.Code, w.Body.String())
	}
	g := relayCall(key, "/zero-team.git/info/refs?service=git-receive-pack", "")
	if strings.Contains(g.Body.String(), "unknown sandbox") || g.Code == http.StatusOK {
		t.Fatalf("git path served an MCP-only sandbox: %d", g.Code)
	}
}
