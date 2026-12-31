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

	tea "charm.land/bubbletea/v2"
)

// TestStartReadsWorkspaceAgainAfterLostConnection: zero-cp goes away during an
// up, then comes back. The screen's start ends with the lost-connection error,
// and the workspace state is read again and shown (the same read as workspace
// inspect); nothing is started again.
func TestStartReadsWorkspaceAgainAfterLostConnection(t *testing.T) {
	old := pollRetries
	pollRetries = 1
	defer func() { pollRetries = old }()
	isolateHome(t)
	sock, err := SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	var (
		mu     sync.Mutex
		state  = "running"
		starts int
		srv    *http.Server
	)
	mux := http.NewServeMux()
	healthOK(mux)
	mux.HandleFunc("/v1/workspaces", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []WorkspaceInfo{{Name: "wr", ID: "ws-1"}}})
	})
	mux.HandleFunc("/v1/operations/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(Operation{ID: "op-1", State: state})
	})
	mux.HandleFunc("/v1/workspaces/ws-1/status", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Status{Sandbox: "z-1: up", Lines: []string{"sandbox z-1: up"}})
	})
	mux.HandleFunc("/v1/workspaces/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		starts++
		mu.Unlock()
		http.Error(w, "unexpected start", http.StatusInternalServerError)
	})
	serve := func() net.Listener {
		ln, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		srv = &http.Server{Handler: mux}
		go srv.Serve(ln)
		return ln
	}
	ln := serve()
	p := &startProc{ch: make(chan tea.Msg, 64), done: make(chan struct{}), quit: make(chan struct{})}
	p.answer = make(chan bool, 1)
	// zero-cp goes away: the poll cannot reach it
	srv.Close()
	ln.Close()

	done := make(chan error, 1)
	go func() {
		done <- lostStart(p, "wr", errNoAnswer, func(msg tea.Msg) bool {
			p.ch <- msg
			return true
		}, 1)
	}()
	// zero-cp is back with the workspace in the same state
	time.Sleep(1200 * time.Millisecond)
	defer srv.Close()
	ln = serve()
	defer ln.Close()

	var end error
	select {
	case end = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the start did not end after zero-cp came back")
	}
	if end == nil || !strings.Contains(end.Error(), "no answer from zero-cp") {
		t.Fatalf("want the lost-connection error, got %v", end)
	}
	var shown []string
	for len(p.ch) > 0 {
		if l, ok := (<-p.ch).(startLine); ok {
			shown = append(shown, l.text)
		}
	}
	if len(shown) == 0 || !strings.Contains(strings.Join(shown, "\n"), "sandbox z-1: up") {
		t.Fatalf("the workspace state was not read again and shown: %q", shown)
	}
	mu.Lock()
	defer mu.Unlock()
	if starts != 0 {
		t.Fatalf("the start was sent again: %d", starts)
	}
}

// TestStartReadsWorkspaceAfterOperationGone: zero-cp restarted and no longer
// has the operation (404). The start ends with the gone error, and the
// workspace state is read and shown.
func TestStartReadsWorkspaceAfterOperationGone(t *testing.T) {
	isolateHome(t)
	sock, err := SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	healthOK(mux)
	mux.HandleFunc("/v1/workspaces", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"items": []WorkspaceInfo{{Name: "wr", ID: "ws-1"}}})
	})
	mux.HandleFunc("/v1/operations/", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/v1/workspaces/ws-1/status", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(Status{Lines: []string{"sandbox z-1: up"}})
	})
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()

	p := &startProc{ch: make(chan tea.Msg, 64), done: make(chan struct{}), quit: make(chan struct{})}
	gone := errors.New("gone")
	_, err = pollOp("op-7")
	if !errors.Is(err, errOpGone) {
		t.Fatalf("want errOpGone, got %v", err)
	}
	end := lostStart(p, "wr", gone, func(msg tea.Msg) bool { p.ch <- msg; return true }, 1)
	if end != gone {
		t.Fatalf("a non-lost error must be returned as it is, got %v", end)
	}
	end = lostStart(p, "wr", err, func(msg tea.Msg) bool { p.ch <- msg; return true }, 1)
	if end == nil || !errors.Is(end, errOpGone) {
		t.Fatalf("want the gone error back, got %v", end)
	}
	var shown []string
	for len(p.ch) > 0 {
		if l, ok := (<-p.ch).(startLine); ok {
			shown = append(shown, l.text)
		}
	}
	if !strings.Contains(strings.Join(shown, "\n"), "sandbox z-1: up") {
		t.Fatalf("the workspace state was not read again: %q", shown)
	}
}
