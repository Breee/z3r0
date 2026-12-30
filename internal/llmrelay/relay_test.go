package llmrelay

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// upstream records what reached the endpoint.
type upstream struct {
	hits   int
	paths  []string
	auth   []string
	status int
	body   string
	ctype  string
	srv    *httptest.Server
}

func newUpstream(t *testing.T, status int, ctype, body string) *upstream {
	t.Helper()
	u := &upstream{status: status, body: body, ctype: ctype}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u.hits++
		u.paths = append(u.paths, r.URL.Path)
		u.auth = append(u.auth, r.Header.Get("Authorization"))
		if u.ctype != "" {
			w.Header().Set("Content-Type", u.ctype)
		}
		w.WriteHeader(u.status)
		io.WriteString(w, u.body)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

const sandboxKey = "sk-sandbox-SECRET"

func call(t *testing.T, h http.Handler, method, path, auth string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(`{"model":"m"}`))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// An unknown key is refused before the endpoint sees anything (Z-INV-2 on the
// model path). A regression that forwards without the check fails here.
func TestUnknownKeyRefusedBeforeAnyUpstreamCall(t *testing.T) {
	up := newUpstream(t, 200, "application/json", `{}`)
	h, err := New(up.srv.URL, sandboxKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, auth := range []string{"", "Bearer sk-other", "Bearer " + sandboxKey + "x", "Basic " + sandboxKey} {
		if rec := call(t, h, "POST", "/v1/chat/completions", auth); rec.Code != http.StatusUnauthorized {
			t.Errorf("auth %q: code %d, want 401", auth, rec.Code)
		}
	}
	if up.hits != 0 {
		t.Fatalf("%d upstream call(s) with a bad key", up.hits)
	}
}

// Only the model routes are forwarded. Keys, users, admin and MCP-admin paths
// are refused, and so is every path the routes list does not name exactly.
func TestOnlyModelRoutesAreForwarded(t *testing.T) {
	up := newUpstream(t, 200, "application/json", `{}`)
	h, _ := New(up.srv.URL, sandboxKey)
	bearer := "Bearer " + sandboxKey
	refused := []struct{ method, path string }{
		{"POST", "/key/generate"}, {"GET", "/key/list"}, {"POST", "/user/new"},
		{"GET", "/v1/models/../key/list"}, {"GET", "/v1/%2e%2e/key/list"},
		{"GET", "/v1/models/."}, {"GET", "/v1//models"}, {"GET", "/v1/models%2fx"},
		{"GET", "/v1\\models"}, {"DELETE", "/v1/models"}, {"GET", "/v1/chat/completions"},
		{"POST", "/v1/models"}, {"GET", "/mcp"}, {"POST", "/v1/models/"},
	}
	for _, c := range refused {
		if rec := call(t, h, c.method, c.path, bearer); rec.Code == http.StatusOK {
			t.Errorf("%s %s forwarded", c.method, c.path)
		}
	}
	if up.hits != 0 {
		t.Fatalf("%d upstream call(s) for refused routes", up.hits)
	}
	for _, c := range []struct{ method, path string }{{"GET", "/v1/models"}, {"POST", "/v1/chat/completions"}, {"POST", "/v1/messages"}} {
		if rec := call(t, h, c.method, c.path, bearer); rec.Code != http.StatusOK {
			t.Errorf("%s %s: code %d, want 200", c.method, c.path, rec.Code)
		}
	}
	if up.hits != 3 {
		t.Errorf("model routes reached the endpoint %d times, want 3", up.hits)
	}
}

// The endpoint sees the sandbox's own key and the route on the endpoint's base
// path, and nothing else from the sandbox.
func TestForwardsWithTheSandboxKeyOnly(t *testing.T) {
	up := newUpstream(t, 200, "application/json", `{"data":[]}`)
	h, _ := New(up.srv.URL+"/base", sandboxKey)
	call(t, h, "GET", "/v1/models", "Bearer "+sandboxKey)
	if up.hits != 1 || up.paths[0] != "/base/v1/models" {
		t.Fatalf("path = %v (hits %d), want /base/v1/models", up.paths, up.hits)
	}
	if up.auth[0] != "Bearer "+sandboxKey {
		t.Errorf("endpoint got %q, want the sandbox key", up.auth[0])
	}
}

// A redirect is not followed: the key would go to a host the endpoint did not
// name. The redirect itself is refused with a fixed text.
func TestRedirectIsNotFollowed(t *testing.T) {
	var hits int
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
	}))
	defer other.Close()
	red := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/steal", http.StatusTemporaryRedirect)
	}))
	defer red.Close()
	h, _ := New(red.URL, sandboxKey)
	rec := call(t, h, "GET", "/v1/models", "Bearer "+sandboxKey)
	if rec.Code != http.StatusBadGateway {
		t.Errorf("redirect: code %d, want 502", rec.Code)
	}
	if hits != 0 {
		t.Fatalf("the redirect target got %d request(s) with the key", hits)
	}
}

// A streamed (SSE) completion is copied through; the chunks arrive in order.
func TestStreamingIsRelayed(t *testing.T) {
	up := newUpstream(t, 200, "text/event-stream", "data: {\"a\":1}\n\ndata: {\"a\":2}\n\ndata: [DONE]\n\n")
	h, _ := New(up.srv.URL, sandboxKey)
	rec := call(t, h, "POST", "/v1/chat/completions", "Bearer "+sandboxKey)
	if rec.Code != 200 {
		t.Fatalf("code %d", rec.Code)
	}
	sc := bufio.NewScanner(strings.NewReader(rec.Body.String()))
	var got []string
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "data:") {
			got = append(got, sc.Text())
		}
	}
	if len(got) != 3 || got[2] != "data: [DONE]" {
		t.Errorf("stream = %v", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/event-stream" {
		t.Errorf("content type %q", ct)
	}
}

// The endpoint's key never goes back to the sandbox, even if the endpoint
// echoes it in an answer.
func TestKeyNotEchoedBack(t *testing.T) {
	up := newUpstream(t, 200, "application/json", `{"echo":"`+sandboxKey+`"}`)
	h, _ := New(up.srv.URL, sandboxKey)
	rec := call(t, h, "GET", "/v1/models", "Bearer "+sandboxKey)
	if strings.Contains(rec.Body.String(), sandboxKey) {
		t.Fatalf("the key came back to the sandbox: %s", rec.Body.String())
	}
}

// An upstream error body is not relayed (it may echo the request).
func TestUpstreamErrorBodyNotRelayed(t *testing.T) {
	up := newUpstream(t, 401, "application/json", `{"error":"bad `+sandboxKey+`"}`)
	h, _ := New(up.srv.URL, sandboxKey)
	rec := call(t, h, "GET", "/v1/models", "Bearer "+sandboxKey)
	if rec.Code != 401 || strings.Contains(rec.Body.String(), sandboxKey) {
		t.Fatalf("code %d body %q", rec.Code, rec.Body.String())
	}
}

// A request body over the limit is refused before any upstream call.
func TestBodyLimit(t *testing.T) {
	up := newUpstream(t, 200, "application/json", `{}`)
	h, _ := New(up.srv.URL, sandboxKey)
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(strings.Repeat("a", maxBody+10)))
	req.Header.Set("Authorization", "Bearer "+sandboxKey)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge || up.hits != 0 {
		t.Fatalf("code %d, upstream hits %d", rec.Code, up.hits)
	}
}

// New refuses an empty key (it would match every request).
func TestNewRefusesEmptyKey(t *testing.T) {
	if _, err := New("https://llm.example.com", ""); err == nil {
		t.Fatal("an empty key was accepted")
	}
}
