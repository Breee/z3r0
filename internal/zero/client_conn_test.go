package zero

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCP serves one operation on a real unix socket under XDG_RUNTIME_DIR, the
// way zero-cp does. stop closes the listener (zero-cp gone); start reopens it
// (zero-cp back), with the same operation still there.
type fakeCP struct {
	t        *testing.T
	sock     string
	mu       sync.Mutex
	op       Operation
	srv      *http.Server
	ln       net.Listener
	polledID string
	starts   int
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
	healthOK(mux)
	mux.HandleFunc("/v1/operations/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.polledID = strings.TrimPrefix(r.URL.Path, "/v1/operations/")
		_ = json.NewEncoder(w).Encode(f.op)
	})
	mux.HandleFunc("/v1/workspaces/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.starts++
		f.mu.Unlock()
		http.Error(w, "unexpected start", http.StatusInternalServerError)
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
	var (
		mu      sync.Mutex
		notices []string
		got     Operation
		err     error
	)
	done := make(chan struct{})
	go func() {
		got, err = pollWithRetry("op-1", func(s string) {
			mu.Lock()
			notices = append(notices, s)
			mu.Unlock()
		})
		close(done)
	}()
	time.Sleep(700 * time.Millisecond)
	f.mu.Lock()
	f.op = Operation{ID: "op-1", State: "succeeded", Result: &Result{Text: "up done"}}
	f.mu.Unlock()
	f.start()
	<-done
	if err != nil || got.State != "succeeded" {
		t.Fatalf("poll after reconnect: %v %+v", err, got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(notices) != 1 || !strings.Contains(notices[0], "lost") {
		t.Fatalf("the user is not told the connection is lost: notices %q", notices)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.polledID != "op-1" || f.starts != 0 {
		t.Fatalf("want op-1 polled and nothing started: polled %q, starts %d", f.polledID, f.starts)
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

// TestNoSocketIsNoAnswer: with no socket, apiDo reports no answer (retried by
// the poll). That is the only case the poll retries.
func TestNoSocketIsNoAnswer(t *testing.T) {
	isolateHome(t)
	_, err := apiDo("GET", "/v1/health", nil, nil)
	if !errors.Is(err, errNoAnswer) {
		t.Fatalf("no socket: want errNoAnswer, got %v", err)
	}
}

// TestSlowAnswerIsNotNoAnswer: a zero-cp that accepts the connection and does
// not answer is not "not running": the error is not errNoAnswer, so the poll
// does not retry it.
func TestSlowAnswerIsNotNoAnswer(t *testing.T) {
	old := apiTimeout
	apiTimeout = 200 * time.Millisecond
	defer func() { apiTimeout = old }()
	isolateHome(t)
	sock, _ := SocketPath()
	os.MkdirAll(filepath.Dir(sock), 0o700)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	_, err = apiDo("GET", "/v1/operations/op-1", nil, nil)
	if err == nil || errors.Is(err, errNoAnswer) {
		t.Fatalf("slow answer: want a non-retried error, got %v", err)
	}
}
