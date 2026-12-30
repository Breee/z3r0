package zero

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeCP serves one operation on a real unix socket under XDG_RUNTIME_DIR, the
// way zero-cp does. stop closes the listener (zero-cp gone); start reopens it
// (zero-cp back), with the same operation still there.
type fakeCP struct {
	t      *testing.T
	sock   string
	op     Operation
	srv    *http.Server
	ln     net.Listener
	polled int
}

func newFakeCP(t *testing.T, op Operation) *fakeCP {
	t.Helper()
	isolateHome(t)
	sock, err := SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	f := &fakeCP{t: t, sock: sock, op: op}
	f.start()
	t.Cleanup(f.stop)
	return f
}

func (f *fakeCP) start() {
	f.t.Helper()
	ln, err := net.Listen("unix", f.sock)
	if err != nil {
		f.t.Fatal(err)
	}
	f.ln = ln
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/operations/", func(w http.ResponseWriter, r *http.Request) {
		f.polled++
		_ = json.NewEncoder(w).Encode(f.op)
	})
	f.srv = &http.Server{Handler: mux}
	go f.srv.Serve(ln)
}

func (f *fakeCP) stop() {
	if f.srv != nil {
		f.srv.Close()
		f.srv = nil
	}
}

// TestPollRetriesWhileZeroCPIsDown: zero-cp goes away for a moment in the
// middle of an operation. The client says so, waits, and reads the operation
// when zero-cp is back; it does not start the operation again.
func TestPollRetriesWhileZeroCPIsDown(t *testing.T) {
	f := newFakeCP(t, Operation{ID: "op-1", State: "running"})
	f.stop()
	done := make(chan struct{})
	var got Operation
	var err error
	go func() {
		got, err = pollWithRetry("op-1", func(string) {})
		close(done)
	}()
	time.Sleep(700 * time.Millisecond)
	f.op = Operation{ID: "op-1", State: "succeeded", Result: &Result{Text: "up done"}}
	f.start()
	<-done
	if err != nil || got.State != "succeeded" {
		t.Fatalf("poll after reconnect: %v %+v", err, got)
	}
}

// TestPollGivesUpWithOperationID: zero-cp never comes back. The error names the
// operation and says it is not started again.
func TestPollGivesUpWithOperationID(t *testing.T) {
	old := pollRetries
	pollRetries = 2
	defer func() { pollRetries = old }()
	isolateHome(t) // no socket at all
	_, err := pollWithRetry("op-9", func(string) {})
	if err == nil || !strings.Contains(err.Error(), "op-9") || !strings.Contains(err.Error(), "not started again") {
		t.Fatalf("want an error naming op-9, got %v", err)
	}
}

// TestPollAnswerErrorIsNotRetried: a 404 from zero-cp is an answer; it returns at once.
func TestPollAnswerErrorIsNotRetried(t *testing.T) {
	isolateHome(t)
	sock, _ := SocketPath()
	os.MkdirAll(filepath.Dir(sock), 0o700)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"code":"not_found","message":"no such operation"}`, http.StatusNotFound)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	start := time.Now()
	if _, err := pollWithRetry("op-x", func(string) {}); err == nil {
		t.Fatal("want the 404 as an error")
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("a 404 was retried for %s", time.Since(start))
	}
}
