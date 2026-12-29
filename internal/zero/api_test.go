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

func testPolicy(hosts ...string) *policy.Policy {
	p := &policy.Policy{Capabilities: append([]string(nil), policy.DefaultCaps...)}
	p.Network.Allow = hosts
	return p
}

func errorsAs(err error, target any) bool { return errors.As(err, target) }

// isolateHome points XDG and HOME at temp dirs so no test touches the user's
// config, state or runtime dir.
func isolateHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
}

// call sends one request through the handler.
func call(t *testing.T, method, path string, body io.Reader, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, body)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	apiHandler(w, r)
	return w
}

func errOf(t *testing.T, w *httptest.ResponseRecorder) Error {
	t.Helper()
	var e Error
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || e.Code == "" {
		t.Fatalf("not an error answer: %d %s", w.Code, w.Body.String())
	}
	return e
}

// TestAPIRefusesBrowserOrigin: any Origin is refused, so no web page drives it.
func TestAPIRefusesBrowserOrigin(t *testing.T) {
	isolateHome(t)
	w := call(t, "GET", "/v1/health", nil, map[string]string{"Origin": "http://evil.example"})
	if w.Code != http.StatusForbidden || errOf(t, w).Code != codeBrowser {
		t.Fatalf("Origin: %d %s", w.Code, w.Body.String())
	}
}

// TestAPIRoutes: unknown path is 404 with a code; a wrong method is 405 with Allow.
func TestAPIRoutes(t *testing.T) {
	isolateHome(t)
	w := call(t, "GET", "/v1/nope", nil, nil)
	if w.Code != http.StatusNotFound || errOf(t, w).Code != codeNotFound {
		t.Fatalf("unknown path: %d", w.Code)
	}
	w = call(t, "DELETE", "/v1/health", nil, nil)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "GET" || errOf(t, w).Code != codeMethod {
		t.Fatalf("wrong method: %d allow %q", w.Code, w.Header().Get("Allow"))
	}
}

// TestAPIHealth: the answer carries the API version the clients check.
func TestAPIHealth(t *testing.T) {
	isolateHome(t)
	w := call(t, "GET", "/v1/health", nil, nil)
	var h Health
	if err := json.Unmarshal(w.Body.Bytes(), &h); err != nil || w.Code != 200 {
		t.Fatalf("health: %d %s", w.Code, w.Body.String())
	}
	if h.APIVersion != APIVersion || h.ZeroVersion == "" {
		t.Fatalf("health: %+v", h)
	}
}

// TestAPIWorkspaceByID: paths use the ID; an unknown ID is 404 with a code.
func TestAPIWorkspaceByID(t *testing.T) {
	isolateHome(t)
	w := call(t, "GET", "/v1/workspaces/z-000000000000", nil, nil)
	if w.Code != http.StatusNotFound || errOf(t, w).Code != codeNotFound {
		t.Fatalf("unknown ID: %d %s", w.Code, w.Body.String())
	}
	w = call(t, "GET", "/v1/workspaces", nil, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"items"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
}

// TestAPIBodyLimitAndStrictJSON: a body over 64 KiB is 413; an unknown field
// is 400 (the contract has no fields that are not declared).
func TestAPIBodyLimitAndStrictJSON(t *testing.T) {
	isolateHome(t)
	big := strings.NewReader(`{"answer":"` + strings.Repeat("x", apiBodyLimit) + `"}`)
	w := call(t, "POST", "/v1/operations/op-1/confirm", big, nil)
	if w.Code != http.StatusRequestEntityTooLarge || errOf(t, w).Code != codeTooLarge {
		t.Fatalf("big body: %d", w.Code)
	}
	w = call(t, "POST", "/v1/operations/op-1/confirm", strings.NewReader(`{"answer":"yes","approve":true}`), nil)
	if w.Code != http.StatusBadRequest || errOf(t, w).Code != codeBadRequest {
		t.Fatalf("unknown field: %d %s", w.Code, w.Body.String())
	}
}

// TestAPIConfirmStates: confirm on an unknown operation is 404; on one that is
// not waiting it is 409 no_confirmation; a bad answer is 400.
func TestAPIConfirmStates(t *testing.T) {
	isolateHome(t)
	w := call(t, "POST", "/v1/operations/op-none/confirm", strings.NewReader(`{"answer":"yes"}`), nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown op: %d", w.Code)
	}
	st := &opState{op: Operation{ID: "op-idle", State: "running"}}
	store.mu.Lock()
	store.m["op-idle"] = st
	store.mu.Unlock()
	w = call(t, "POST", "/v1/operations/op-idle/confirm", strings.NewReader(`{"answer":"yes"}`), nil)
	if w.Code != http.StatusConflict || errOf(t, w).Code != codeNoConfirm {
		t.Fatalf("not waiting: %d %s", w.Code, w.Body.String())
	}
	w = call(t, "POST", "/v1/operations/op-idle/confirm", strings.NewReader(`{"answer":"maybe"}`), nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad answer: %d", w.Code)
	}
}

// TestAPIConfirmSingleUse: the first answer to a waiting operation is taken;
// a second answer is refused, and no is a no.
func TestAPIConfirmSingleUse(t *testing.T) {
	isolateHome(t)
	st := &opState{op: Operation{ID: "op-wait", State: "needs_confirmation"}, pending: &needsConfirm{}, answer: make(chan bool, 1)}
	store.mu.Lock()
	store.m["op-wait"] = st
	store.mu.Unlock()
	w := call(t, "POST", "/v1/operations/op-wait/confirm", strings.NewReader(`{"answer":"no"}`), nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("first answer: %d %s", w.Code, w.Body.String())
	}
	if <-st.answer {
		t.Fatal("no was taken as yes")
	}
	w = call(t, "POST", "/v1/operations/op-wait/confirm", strings.NewReader(`{"answer":"yes"}`), nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("second answer: %d", w.Code)
	}
}

// TestAPINeedsConfirmationBindsHashes: a decision is used only for the exact
// shown policy and base; any other policy stops again in needs_confirmation.
func TestAPINeedsConfirmationBindsHashes(t *testing.T) {
	shown := testPolicy("a.example")
	from := testPolicy()
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir()}
	s.decision = &decision{ShownHash: policyHash(testPolicy("b.example")), FromHash: policyHash(from)}
	_, err := s.approvePolicy(shown)
	var need *needsConfirm
	if !errorsAs(err, &need) {
		t.Fatalf("a decision for another policy passed: %v", err)
	}
	s.decision = &decision{ShownHash: policyHash(shown), FromHash: policyHash(from)}
	if _, err := s.approvePolicy(shown); err != nil {
		t.Fatalf("the decision for exactly this policy was refused: %v", err)
	}
}

// TestAPIAnswersHaveNoSecret: error answers go through core.Clean and carry
// no ANSI escape or secret-shaped text from the error.
func TestAPIAnswersHaveNoSecret(t *testing.T) {
	isolateHome(t)
	w := call(t, "GET", "/v1/workspaces/%1B%5D0;evil%07", nil, nil)
	if strings.Contains(w.Body.String(), "\x1b") || strings.Contains(w.Body.String(), "\x07") {
		t.Fatalf("control bytes in answer: %q", w.Body.String())
	}
}

// TestAPINoTCPListener: the server is on the socket only; serving takes a
// listener from the socket path.
func TestAPINoTCPListener(t *testing.T) {
	isolateHome(t)
	sock := filepath.Join(t.TempDir(), "zero-cp.sock")
	l, err := listenSock(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, ok := l.Addr().(*net.UnixAddr); !ok {
		t.Fatalf("listener is %T, not a unix socket", l.Addr())
	}
}
