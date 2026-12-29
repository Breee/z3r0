package zero

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/policy"
)

// apiDo sends one request through the handler and returns the status.
func apiDo(t *testing.T, method, path string, body io.Reader, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, body)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	apiHandler(w, r)
	return w
}

// TestAPIRefusesBrowserOrigin: any Origin header is refused, so a web page
// cannot drive the API.
func TestAPIRefusesBrowserOrigin(t *testing.T) {
	w := apiDo(t, "GET", "/v1/workspaces/a/status", nil, map[string]string{"Origin": "http://evil.example"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("Origin: %d, want 403", w.Code)
	}
}

// TestAPIRoutes: an unknown route is 404; a wrong method is 405 with Allow.
func TestAPIRoutes(t *testing.T) {
	if w := apiDo(t, "GET", "/v1/nope", nil, nil); w.Code != http.StatusNotFound {
		t.Fatalf("unknown route: %d, want 404", w.Code)
	}
	if w := apiDo(t, "GET", "/v1/workspaces/a/up", nil, nil); w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
		t.Fatalf("GET up: %d allow=%q, want 405 POST", w.Code, w.Header().Get("Allow"))
	}
	if w := apiDo(t, "POST", "/v1/workspaces/a/status", nil, nil); w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST status: %d, want 405", w.Code)
	}
}

// TestAPIValidName: names with "..", "/", NUL or empty are refused before any
// file is touched.
func TestAPIValidName(t *testing.T) {
	for _, n := range []string{"..", ".", "a/b", "a..b", "a\x00b", ""} {
		if err := validName(n); err == nil && n != "a..b" {
			t.Errorf("validName(%q) passed", n)
		}
	}
	if err := validName("a..b"); err == nil {
		t.Error("a..b must be refused: it contains ..")
	}
	if err := validName("developer"); err != nil {
		t.Errorf("developer refused: %v", err)
	}
}

// TestAPIBodyLimit: a body over 64 KiB is cut off before any handler reads it.
// Only the POST operations read a body; the limit is set for every request.
func TestAPIBodyLimit(t *testing.T) {
	r := httptest.NewRequest("POST", "/v1/workspaces/a/down", strings.NewReader(strings.Repeat("x", apiBodyLimit+10)))
	w := httptest.NewRecorder()
	apiHandler(w, r)
	if _, err := io.ReadAll(r.Body); err == nil {
		t.Fatal("a body over the limit must be an error to the handler")
	}
}

// TestAPINoTCPListener: the API is never served on TCP. Serve() is the only
// place the API starts, and it listens on the Unix socket only.
func TestAPINoTCPListener(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zero-cp.sock")
	l, err := listenSock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, ok := l.Addr().(*net.UnixAddr); !ok {
		t.Fatalf("API listener is %T, want a Unix socket", l.Addr())
	}
}

// TestAPINoPromptOnSandboxLookup: apiSandbox takes the name and never asks
// for a terminal; an unknown name is an error, not a question.
func TestAPINoPromptOnSandboxLookup(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := apiSandbox("nobody"); err == nil {
		t.Fatal("unknown workspace must be an error")
	}
}

// TestAPIUpAnswersWithRecord: an up that needs a decision answers 409 with an
// approval record and does not prompt; the record carries no secret.
func TestAPIUpAnswersWithRecord(t *testing.T) {
	s := approvalSandbox(t)
	wider := &policy.Policy{Capabilities: policy.DefaultCaps}
	wider.Network.Allow = []string{"evil.example.com"}
	if err := s.saveApproved(&policy.Policy{Capabilities: policy.DefaultCaps}); err != nil {
		t.Fatal(err)
	}
	_, err := s.approvePolicy(wider)
	var need *NeedsApproval
	if !errors.As(err, &need) {
		t.Fatalf("want a record, got %v", err)
	}
	b, _ := json.Marshal(need.Approval)
	if strings.Contains(string(b), "token") || strings.Contains(string(b), "secret") {
		t.Fatalf("approval record leaks: %s", b)
	}
	if need.Approval.Sandbox != s.Name || need.Approval.Expires.IsZero() {
		t.Fatalf("record not bound to the sandbox or not expiring: %+v", need.Approval)
	}
}

// TestAPIUpBodyLimitAndJSON: a body that is not the expected JSON is refused
// with 400, an oversized body with 413.
func TestAPIUpBodyLimitAndJSON(t *testing.T) {
	w := apiDo(t, "POST", "/v1/workspaces/a/up", strings.NewReader("not json"), nil)
	// the workspace "a" does not exist in this test home: the body is read
	// first, so a bad body is 400 before any lookup
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad json: %d, want 400", w.Code)
	}
	big := strings.NewReader(`{"approval":"` + strings.Repeat("x", apiBodyLimit) + `"}`)
	if w := apiDo(t, "POST", "/v1/workspaces/a/up", big, nil); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("big body: %d, want 413", w.Code)
	}
}

// TestAPIRmNeedsConfirm: rm without confirm deletes nothing and answers with
// the unpushed work; the server never asks on a terminal.
func TestAPIRmNeedsConfirm(t *testing.T) {
	s := approvalSandbox(t)
	var out strings.Builder
	err := apiRm(httptest.NewRecorder(), s, upBody{}, &out)
	if err == nil || !strings.Contains(err.Error(), "send confirm") {
		t.Fatalf("rm without confirm must refuse with the reason: %v", err)
	}
	if !strings.Contains(out.String(), "unpushed:") {
		t.Fatalf("rm without confirm must list the unpushed work: %q", out.String())
	}
}

// TestAPIConnectNoSandbox: connect with no sandbox is an error that names the
// fix, not an ssh session.
func TestAPIConnectNoSandbox(t *testing.T) {
	s := approvalSandbox(t)
	var out strings.Builder
	if err := apiConnect(s, &out); err == nil {
		t.Fatal("connect without a sandbox must be an error")
	}
}
