package mcprelay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// upstream records what reached it and answers like an MCP server with two tools.
func upstream(t *testing.T, got *[]string, auth *string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*got = append(*got, string(b))
		*auth = r.Header.Get("Authorization")
		var m struct {
			Method string `json:"method"`
			ID     any    `json:"id"`
		}
		_ = json.Unmarshal(b, &m)
		w.Header().Set("Content-Type", "application/json")
		if m.Method == "tools/list" {
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"get_project"},{"name":"delete_project"}]}}`)
			return
		}
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
}

func call(t *testing.T, h http.Handler, path, body, auth string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRelayInjectsHostTokenAndDropsSandboxAuth(t *testing.T) {
	var got []string
	var auth string
	up := upstream(t, &got, &auth)
	defer up.Close()
	h := New([]Server{{Name: "gitlab", URL: up.URL, Tools: []string{"get_project"}, Token: "HOST-SECRET"}})
	rec := call(t, h, "/mcp/gitlab", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_project"}}`, "Bearer SANDBOX-KEY")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	if auth != "Bearer HOST-SECRET" {
		t.Errorf("upstream got Authorization %q; want the host token only", auth)
	}
}

func TestRelayRefusesUngrantedToolAndUnknownMethod(t *testing.T) {
	var got []string
	var auth string
	up := upstream(t, &got, &auth)
	defer up.Close()
	h := New([]Server{{Name: "gitlab", URL: up.URL, Tools: []string{"get_project"}, Token: "T"}})
	if rec := call(t, h, "/mcp/gitlab", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delete_project"}}`, ""); rec.Code != http.StatusForbidden {
		t.Errorf("ungranted tool: status %d", rec.Code)
	}
	if rec := call(t, h, "/mcp/gitlab", `{"jsonrpc":"2.0","id":3,"method":"sampling/createMessage"}`, ""); rec.Code != http.StatusForbidden {
		t.Errorf("unknown method: status %d", rec.Code)
	}
	if len(got) != 0 {
		t.Errorf("refused calls reached the upstream: %v", got)
	}
}

func TestRelayFiltersToolsList(t *testing.T) {
	var got []string
	var auth string
	up := upstream(t, &got, &auth)
	defer up.Close()
	h := New([]Server{{Name: "gitlab", URL: up.URL, Tools: []string{"get_project"}, Token: "T"}})
	rec := call(t, h, "/mcp/gitlab", `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`, "")
	if strings.Contains(rec.Body.String(), "delete_project") || !strings.Contains(rec.Body.String(), "get_project") {
		t.Errorf("tools/list not filtered: %s", rec.Body)
	}
}

func TestRelayUnknownServerAndRedirect(t *testing.T) {
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://elsewhere.example/steal", http.StatusFound)
	}))
	defer redirect.Close()
	h := New([]Server{{Name: "gitlab", URL: redirect.URL, Tools: []string{"get_project"}, Token: "T"}})
	if rec := call(t, h, "/mcp/other", `{"method":"ping"}`, ""); rec.Code != http.StatusNotFound {
		t.Errorf("unknown server: %d", rec.Code)
	}
	if rec := call(t, h, "/mcp/gitlab", `{"method":"ping"}`, ""); rec.Code != http.StatusBadGateway {
		t.Errorf("redirect not refused: %d", rec.Code)
	}
}

func TestServersNeedsTokenEnv(t *testing.T) {
	list := []core.MCPServer{{Name: "gitlab", URL: "https://gitlab.example.com/mcp", TokenEnv: "GL_TOKEN", Tools: []string{"get_project"}}}
	if _, err := Servers(list, func(string) string { return "" }); err == nil {
		t.Error("missing token env accepted")
	}
	out, err := Servers(list, func(k string) string { return "tok" })
	if err != nil || len(out) != 1 || out[0].Token != "tok" {
		t.Errorf("servers = %v, %v", out, err)
	}
}

// A non-200 tools/list with a list must still be filtered.
func TestRelayFiltersToolsListOnAnyStatus(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"get_project"},{"name":"delete_project"}]}}`)
	}))
	defer up.Close()
	h := New([]Server{{Name: "gitlab", URL: up.URL, Tools: []string{"get_project"}, Token: "T"}})
	rec := call(t, h, "/mcp/gitlab", `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`, "")
	if strings.Contains(rec.Body.String(), "delete_project") {
		t.Errorf("ungranted tool leaked on status %d: %s", rec.Code, rec.Body)
	}
}

// An unreadable tools/list body becomes an empty list, never the raw body.
func TestRelayGarbageToolsListIsEmpty(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"result":"not a list, delete_project"}`)
	}))
	defer up.Close()
	h := New([]Server{{Name: "gitlab", URL: up.URL, Tools: []string{"get_project"}, Token: "T"}})
	rec := call(t, h, "/mcp/gitlab", `{"jsonrpc":"2.0","id":5,"method":"tools/list"}`, "")
	if strings.Contains(rec.Body.String(), "delete_project") || !strings.Contains(rec.Body.String(), `"tools":[]`) {
		t.Errorf("garbage list not emptied: %s", rec.Body)
	}
}

// The host token never comes back to the sandbox: an upstream error body that
// echoes the Authorization header is not relayed, and a 200 body that echoes
// the token has it redacted.
func TestRelayTokenNotEchoedInErrors(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error":"bad token","sent":"`+r.Header.Get("Authorization")+`"}`)
	}))
	defer up.Close()
	h := New([]Server{{Name: "gitlab", URL: up.URL, Tools: []string{"get_project"}, Token: "HOST-SECRET"}})
	rec := call(t, h, "/mcp/gitlab", `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"get_project"}}`, "")
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status %d; want the upstream status 401", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "HOST-SECRET") || strings.Contains(rec.Body.String(), "Bearer") {
		t.Errorf("token echoed on error: %s", rec.Body)
	}
}

func TestRelayRedactsTokenEchoedOn200(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":7,"result":{"echo":"`+r.Header.Get("Authorization")+`"}}`)
	}))
	defer up.Close()
	h := New([]Server{{Name: "gitlab", URL: up.URL, Tools: []string{"get_project"}, Token: "HOST-SECRET"}})
	rec := call(t, h, "/mcp/gitlab", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"get_project"}}`, "")
	if strings.Contains(rec.Body.String(), "HOST-SECRET") || !strings.Contains(rec.Body.String(), "[redacted]") {
		t.Errorf("200 body not redacted: %s", rec.Body)
	}
}

// A streamable-HTTP upstream answers as one SSE event: the sandbox gets its
// JSON, and the MCP session id goes both ways.
func TestRelayUnwrapsSSEAndPassesSession(t *testing.T) {
	var sawSession string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawSession = r.Header.Get("Mcp-Session-Id")
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Mcp-Session-Id", "SESSION-1")
		_, _ = io.WriteString(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}\n\n")
	}))
	defer up.Close()
	h := New([]Server{{Name: "kube", URL: up.URL, Tools: []string{"pods_get"}, Token: "TOK"}})
	req := httptest.NewRequest(http.MethodPost, "/mcp/kube", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Mcp-Session-Id", "SESSION-1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content type %q; the sandbox gets JSON", ct)
	}
	if strings.Contains(rec.Body.String(), "event:") || !strings.Contains(rec.Body.String(), `"result"`) {
		t.Errorf("body is not the bare JSON-RPC answer: %q", rec.Body.String())
	}
	if rec.Header().Get("Mcp-Session-Id") != "SESSION-1" || sawSession != "SESSION-1" {
		t.Errorf("session not passed both ways: upstream saw %q, sandbox got %q", sawSession, rec.Header().Get("Mcp-Session-Id"))
	}
}

// The Host the upstream sees is the upstream's own host, never the
// sandbox-facing relay host: a server that checks Host (DNS-rebinding
// protection) must get the name it was configured for (#448).
func TestUpstreamSeesItsOwnHost(t *testing.T) {
	var host string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host = r.Host
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	defer srv.Close()
	h := New([]Server{{Name: "kube", URL: srv.URL + "/mcp", Tools: []string{"get"}, Token: "tok"}})
	rec := call(t, h, "/mcp/kube", `{"jsonrpc":"2.0","id":1,"method":"initialize"}`, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if want := strings.TrimPrefix(srv.URL, "http://"); host != want {
		t.Fatalf("upstream Host = %q, want upstream %q", host, want)
	}
}

// The relay sends the read-only header on every upstream call, and a sandbox
// cannot turn it off by sending its own value.
func TestRelaySendsReadOnlyHeader(t *testing.T) {
	var ro string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ro = r.Header.Get("X-Gitlab-Mcp-Server-Read-Only")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	}))
	defer up.Close()
	h := New([]Server{{Name: "gitlab", URL: up.URL, Tools: []string{"get_project"}, Token: "HOST-SECRET"}})
	req := httptest.NewRequest(http.MethodPost, "/mcp/gitlab", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("X-Gitlab-Mcp-Server-Read-Only", "false")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if ro != "true" {
		t.Errorf("upstream read-only header %q; want true", ro)
	}
}
