package zero

import (
	"encoding/json"
	"errors"
	"github.com/Breee/z3r0/internal/ops"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	// The install record is the host's: a test reads its own, or none (#559).
	old := opencodePathsFile
	opencodePathsFile = filepath.Join(t.TempDir(), "paths")
	t.Cleanup(func() { opencodePathsFile = old })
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
	op := store.Start("z-aaaaaaaaaaaa", "up", func(func(string, []string) bool, io.Writer) error { return nil })
	w = call(t, "POST", "/v1/operations/"+op.ID+"/confirm", strings.NewReader(`{"answer":"yes"}`), nil)
	if w.Code != http.StatusConflict || errOf(t, w).Code != codeNoConfirm {
		t.Fatalf("not waiting: %d %s", w.Code, w.Body.String())
	}
	w = call(t, "POST", "/v1/operations/"+op.ID+"/confirm", strings.NewReader(`{"answer":"maybe"}`), nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad answer: %d", w.Code)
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

// TestAPIRename: the rename route answers 404 for an unknown ID, 400 for an
// empty name, 409 when the new name is taken, and 200 with the renamed
// workspace under the same ID.
func TestAPIRename(t *testing.T) {
	name, _ := startFirstRunServer(t)
	id := idOf(name)
	if w := call(t, "POST", "/v1/workspaces/z-000000000000/rename", strings.NewReader(`{"name":"x"}`), nil); w.Code != 404 {
		t.Errorf("unknown ID: %d %s", w.Code, w.Body.String())
	}
	if w := call(t, "POST", "/v1/workspaces/"+id+"/rename", strings.NewReader(`{"name":""}`), nil); w.Code != 400 {
		t.Errorf("empty name: %d %s", w.Code, w.Body.String())
	}
	if w := call(t, "POST", "/v1/workspaces/"+id+"/rename", strings.NewReader(`{"name":"x","bogus":1}`), nil); w.Code != 400 {
		t.Errorf("unknown field: %d %s", w.Code, w.Body.String())
	}
	if w := call(t, "POST", "/v1/workspaces/"+id+"/rename", strings.NewReader(`{"name":"first"}`), nil); w.Code != 409 {
		t.Errorf("own name is taken: %d %s", w.Code, w.Body.String())
	}
	w := call(t, "POST", "/v1/workspaces/"+id+"/rename", strings.NewReader(`{"name":"renamed"}`), nil)
	if w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	var ws WorkspaceInfo
	json.Unmarshal(w.Body.Bytes(), &ws)
	if ws.ID != id || ws.Name != "renamed" || ws.Owner != "local" {
		t.Errorf("answer: %+v, want the same ID under the new name", ws)
	}
}

// TestPendingQuestionDoesNotBlockOtherWorkspaces: an operation that waits for
// the user's answer on one workspace holds only that workspace's lock. Another
// workspace's operation runs to its end meanwhile. With one process-wide lock
// (the old opMu) the second operation never starts and the test fails.
func TestPendingQuestionDoesNotBlockOtherWorkspaces(t *testing.T) {
	isolateHome(t)
	asking := store.Start("z-aaaaaaaaaaa1", "up", func(ask func(string, []string) bool, out io.Writer) error {
		wsMu("first").Lock()
		defer wsMu("first").Unlock()
		ask(ops.Widen, []string{"network x"})
		return nil
	})
	// wait until asking is waiting for its answer
	for i := 0; ; i++ {
		if op, _ := store.Get(asking.ID); op.State == ops.NeedsConfirmation {
			break
		}
		if i > 400 {
			t.Fatal("the first operation never asked")
		}
		time.Sleep(5 * time.Millisecond)
	}
	done := make(chan struct{})
	other := store.Start("z-aaaaaaaaaaa2", "up", func(func(string, []string) bool, io.Writer) error {
		wsMu("second").Lock()
		wsMu("second").Unlock()
		close(done)
		return nil
	})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("a pending question on one workspace blocked another workspace")
	}
	_ = other
	if err := store.Confirm(asking.ID, false); err != nil {
		t.Fatal(err)
	}
}

// TestAPIRejectsTrailingJSON: one JSON value per body. A second value or
// junk after the first is a bad request, not silently ignored. Without the
// check in decodeBody the trailing data is accepted.
func TestAPIRejectsTrailingJSON(t *testing.T) {
	isolateHome(t)
	for _, body := range []string{`{"answer":"yes"} {"answer":"no"}`, `{"answer":"yes"}garbage`} {
		w := call(t, "POST", "/v1/operations/op-none/confirm", strings.NewReader(body), nil)
		if w.Code != http.StatusBadRequest || errOf(t, w).Code != codeBadRequest {
			t.Errorf("body %q: %d %s; want 400 bad_request", body, w.Code, w.Body.String())
		}
	}
	w := call(t, "POST", "/v1/operations/op-none/confirm", strings.NewReader(`{"answer":"yes"}   `), nil)
	if w.Code != http.StatusNotFound {
		t.Errorf("trailing whitespace is not a second value: %d", w.Code)
	}
}

// TestOpGoneAfterRestartSaysWhatToDo: operations live in the server's memory,
// so after zero-cp restarts an ID the client holds is 404. The client must say
// zero-cp restarted and what to run, not just "no operation". Without the
// wording in pollOp the message is the bare server error.
func TestOpGoneAfterRestartSaysWhatToDo(t *testing.T) {
	isolateHome(t)
	sock, err := SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	l, err := listenSock(sock)
	if err != nil {
		t.Fatal(err)
	}
	go apiServer(l)
	t.Cleanup(func() { l.Close() })
	_, err = pollOp("op-0000000000000000")
	if err == nil || !strings.Contains(err.Error(), "restarted") || !strings.Contains(err.Error(), "zero -w NAME workspace inspect") {
		t.Fatalf("an operation gone after a restart: %v", err)
	}
}

// TestAPIMaxInputBound: a limit that overflows int64 when shifted to bytes is
// refused, and the largest allowed one is accepted.
func TestAPIMaxInputBound(t *testing.T) {
	if err := checkUp(&UpRequest{MaxInputMiB: maxInputMiBLimit + 1}); err == nil {
		t.Fatal("an overflowing maxInputMiB was accepted")
	}
	if err := checkUp(&UpRequest{MaxInputMiB: 1 << 62}); err == nil {
		t.Fatal("a huge maxInputMiB was accepted")
	}
	if err := checkUp(&UpRequest{MaxInputMiB: maxInputMiBLimit}); err != nil {
		t.Fatalf("the largest allowed limit was refused: %v", err)
	}
	if w := call(t, "POST", "/v1/workspaces/z-000000000000/up", strings.NewReader(`{"maxInputMiB":4611686018427387904}`), nil); w.Code == http.StatusAccepted {
		t.Fatal("an overflowing limit started an operation")
	}
}

// TestRenameLockKeyIsName: a rename takes the same lock as operations on the
// workspace (keyed by its name, as serveStart does), and an unknown ID creates no
// lock entry at all.
func TestRenameLockKeyIsName(t *testing.T) {
	name, _ := startFirstRunServer(t)
	id := idOf(name)
	before := len(wsLocks)
	if w := call(t, "POST", "/v1/workspaces/z-ffffffffffff/rename", strings.NewReader(`{"name":"x"}`), nil); w.Code != 404 {
		t.Fatalf("unknown ID: %d", w.Code)
	}
	if len(wsLocks) != before {
		t.Fatalf("an unknown ID created %d lock entries", len(wsLocks)-before)
	}
	mu := wsMu(name)
	mu.Lock()
	done := make(chan int, 1)
	go func() {
		w := call(t, "POST", "/v1/workspaces/"+id+"/rename", strings.NewReader(`{"name":"renamed"}`), nil)
		done <- w.Code
	}()
	select {
	case <-done:
		t.Fatal("rename ran while an operation held the workspace lock")
	case <-time.After(100 * time.Millisecond):
	}
	mu.Unlock()
	if code := <-done; code != 200 {
		t.Fatalf("rename after the lock: %d", code)
	}
}
