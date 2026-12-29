package zero

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"
)

// The API of zero-cp (ADR 0096): HTTP/1.1 on the user's Unix socket, under
// /v1. The contract is docs/api/openapi.yaml; the types below are its schemas
// and a test fails when they drift. The API never prompts: an operation that
// needs the user's answer stops in state needs_confirmation and waits for
// POST /v1/operations/{id}/confirm.

// APIVersion is the version of this contract. A client refuses a server with
// another one.
const APIVersion = "1"

const (
	apiBodyLimit = 64 << 10
	logPage      = 200
)

// confirmTimeout is how long an operation waits for the user's answer; then
// it is a no. A variable so a test can shorten it.
var confirmTimeout = 5 * time.Minute

// Error codes (stable; docs/api/openapi.yaml lists them).
const (
	codeBadRequest   = "bad_request"
	codeNotFound     = "not_found"
	codeMethod       = "method_not_allowed"
	codeTooLarge     = "too_large"
	codeConflict     = "conflict"
	codeFailed       = "failed"
	codeNoConfirm    = "no_confirmation"
	codeBrowser      = "browser_refused"
	codeNotAvailable = "not_available"
)

// Error is the body of every failed answer.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Health answers GET /v1/health.
type Health struct {
	APIVersion  string `json:"apiVersion"`
	ZeroVersion string `json:"zeroVersion"`
}

// Workspace is one workspace in the API. Paths use ID; Name may change.
type WorkspaceInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Owner string `json:"owner"`
}

// Operation is what up, down and rm answer with (202) and what
// GET /v1/operations/{id} returns.
type Operation struct {
	ID        string   `json:"id"`
	Workspace string   `json:"workspace"`
	Kind      string   `json:"kind"`
	State     string   `json:"state"` // running, needs_confirmation, succeeded, failed, cancelled
	Progress  []string `json:"progress"`
	Error     *Error   `json:"error,omitempty"`
	Result    *Result  `json:"result,omitempty"`
}

// Result is the diff of a needs_confirmation operation, or the outcome of one
// that finished.
type Result struct {
	Widens []string `json:"widens,omitempty"`
	Text   string   `json:"text,omitempty"`
}

// LogPage answers GET /v1/workspaces/{id}/logs?after=<cursor>.
type LogPage struct {
	Items []string `json:"items"`
	Next  string   `json:"next"`
}

// Confirm is the body of POST /v1/operations/{id}/confirm.
type Confirm struct {
	Answer string `json:"answer"` // yes or no
}

// ops is the operation store: in memory, one per zero-cp.
type ops struct {
	mu sync.Mutex
	m  map[string]*opState
}

type opState struct {
	op      Operation
	sb      *Sandbox
	kind    string
	pending *needsConfirm
	answer  chan bool
	timer   *time.Timer
}

var errNotConfirmed = errors.New("not confirmed: nothing changed")

var store = &ops{m: map[string]*opState{}}

func newOpID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "op-" + hex.EncodeToString(b)
}

// apiServer serves the socket.
func apiServer(l net.Listener) error {
	srv := &http.Server{
		Handler:           http.HandlerFunc(apiHandler),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      2 * time.Minute,
		IdleTimeout:       time.Minute,
		MaxHeaderBytes:    64 << 10,
	}
	return srv.Serve(&peerListener{Listener: l, ok: peerOK})
}

// (apiServer returns only when the listener is closed for good: Serve retries
// temporary Accept errors itself, so one bad connection does not end the API.)

// peerListener drops every connection whose peer is not this user.
type peerListener struct {
	net.Listener
	ok func(net.Conn) bool // peerOK in production; a test sets its own
}

func (p *peerListener) Accept() (net.Conn, error) {
	for {
		c, err := p.Listener.Accept()
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return nil, err
		}
		if p.ok(c) {
			return c, nil
		}
		c.Close()
	}
}

// route is one row of the operation table.
type route struct {
	method string
	match  func(parts []string) bool
	serve  func(w http.ResponseWriter, r *http.Request, parts []string)
}

var routes = []route{
	{"GET", func(p []string) bool { return len(p) == 1 && p[0] == "health" }, serveHealth},
	{"GET", func(p []string) bool { return len(p) == 1 && p[0] == "workspaces" }, serveList},
	{"GET", func(p []string) bool { return len(p) == 2 && p[0] == "workspaces" }, serveGet},
	{"POST", func(p []string) bool { return len(p) == 3 && p[0] == "workspaces" && opKind(p[2]) }, serveStart},
	{"GET", func(p []string) bool { return len(p) == 3 && p[0] == "workspaces" && p[2] == "logs" }, serveLogs},
	{"GET", func(p []string) bool { return len(p) == 2 && p[0] == "operations" }, serveOp},
	{"POST", func(p []string) bool { return len(p) == 3 && p[0] == "operations" && p[2] == "confirm" }, serveConfirm},
}

func opKind(s string) bool { return s == "up" || s == "down" || s == "rm" }

func apiHandler(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(r.Header.Get("Origin")) != "" {
		apiError(w, http.StatusForbidden, codeBrowser, "requests from a browser are refused; the API is for zero's own client")
		return
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, apiBodyLimit)
	}
	p, ok := strings.CutPrefix(r.URL.Path, "/v1/")
	if !ok {
		apiError(w, http.StatusNotFound, codeNotFound, "no such path; see docs/api/openapi.yaml")
		return
	}
	parts := strings.Split(p, "/")
	allowed := ""
	for _, rt := range routes {
		if !rt.match(parts) {
			continue
		}
		if r.Method != rt.method {
			allowed = rt.method
			continue
		}
		rt.serve(w, r, parts)
		return
	}
	if allowed != "" {
		w.Header().Set("Allow", allowed)
		apiError(w, http.StatusMethodNotAllowed, codeMethod, "this path takes "+allowed)
		return
	}
	apiError(w, http.StatusNotFound, codeNotFound, "no such path; see docs/api/openapi.yaml")
}

func serveHealth(w http.ResponseWriter, _ *http.Request, _ []string) {
	writeJSON(w, http.StatusOK, Health{APIVersion: APIVersion, ZeroVersion: Version()})
}

func serveList(w http.ResponseWriter, _ *http.Request, _ []string) {
	c, err := loadConfig()
	if err != nil {
		apiError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	list := []WorkspaceInfo{}
	for name := range c.Workspaces {
		list = append(list, WorkspaceInfo{ID: workspace.Lookup(c.IDs, name), Name: name, Owner: "local"})
	}
	writeJSON(w, http.StatusOK, map[string][]WorkspaceInfo{"items": list})
}

func serveGet(w http.ResponseWriter, _ *http.Request, p []string) {
	ws, ok := apiWorkspace(w, p[1])
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, ws)
}

// apiWorkspace finds the workspace by ID; an unknown ID is 404.
func apiWorkspace(w http.ResponseWriter, id string) (WorkspaceInfo, bool) {
	c, err := loadConfig()
	if err != nil {
		apiError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return WorkspaceInfo{}, false
	}
	for name := range c.Workspaces {
		if workspace.Lookup(c.IDs, name) == id {
			return WorkspaceInfo{ID: id, Name: name, Owner: "local"}, true
		}
	}
	apiError(w, http.StatusNotFound, codeNotFound, "no workspace "+id+" (zero workspace list lists them)")
	return WorkspaceInfo{}, false
}

// serveStart starts up, down or rm as an operation and answers 202.
func serveStart(w http.ResponseWriter, r *http.Request, p []string) {
	ws, ok := apiWorkspace(w, p[1])
	if !ok {
		return
	}
	kind := p[2]
	s, err := apiSandbox(ws.Name)
	if err != nil {
		apiError(w, http.StatusNotFound, codeNotFound, err.Error())
		return
	}
	st := &opState{sb: s, kind: kind}
	st.op = Operation{ID: newOpID(), Workspace: ws.ID, Kind: kind, State: "running", Progress: []string{}}
	store.mu.Lock()
	store.m[st.op.ID] = st
	store.mu.Unlock()
	go st.run()
	writeJSON(w, http.StatusAccepted, store.snapshot(st))
}

// run executes the operation. A widened policy stops it in needs_confirmation
// until the answer comes or confirmTimeout passes (no answer is No).
func (st *opState) run() {
	var out bytes.Buffer
	var err error
	switch st.kind {
	case "up":
		err = st.up(&out)
	case "down":
		err = st.sb.Pause(&out)
	case "rm":
		err = st.sb.Rm(&out, true)
	}
	store.finish(st, out.String(), err)
}

func (st *opState) up(out io.Writer) error {
	lk, err := st.sb.acquireLock()
	if err != nil {
		return err
	}
	defer lk.release()
	defer func() { st.sb.decision = nil }() // single use: the yes covers this run only
	for {
		_, err := st.sb.up(out)
		var need *needsConfirm
		if !errors.As(err, &need) {
			return err
		}
		if !store.ask(st, need) {
			return errNotConfirmed
		}
		st.sb.decision = &decision{ShownHash: need.ShownHash, FromHash: need.FromHash}
	}
}

// ask puts the operation in needs_confirmation and waits for the answer. It
// returns true only for yes, and false on no or after the timeout.
func (s *ops) ask(st *opState, need *needsConfirm) bool {
	st.answer = make(chan bool, 1)
	s.mu.Lock()
	st.pending = need
	st.op.State = "needs_confirmation"
	st.op.Result = &Result{Widens: need.Widens}
	s.mu.Unlock()
	select {
	case yes := <-st.answer:
		return yes
	case <-time.After(confirmTimeout):
		return false
	}
}

func (s *ops) finish(st *opState, text string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.pending = nil
	st.op.Result = &Result{Text: lastLine(text)}
	if err != nil {
		st.op.State = "failed"
		st.op.Error = &Error{Code: codeFailed, Message: core.Clean(err.Error())}
		return
	}
	st.op.State = "succeeded"
}

func (s *ops) snapshot(st *opState) Operation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return st.op
}

func serveOp(w http.ResponseWriter, _ *http.Request, p []string) {
	store.mu.Lock()
	st, ok := store.m[p[1]]
	store.mu.Unlock()
	if !ok {
		apiError(w, http.StatusNotFound, codeNotFound, "no operation "+p[1])
		return
	}
	writeJSON(w, http.StatusOK, store.snapshot(st))
}

// serveConfirm takes the user's answer to a needs_confirmation operation. Any
// other state, a second answer, or an unknown ID is refused.
func serveConfirm(w http.ResponseWriter, r *http.Request, p []string) {
	var c Confirm
	if err := decodeBody(w, r, &c); err != nil {
		return
	}
	if c.Answer != "yes" && c.Answer != "no" {
		apiError(w, http.StatusBadRequest, codeBadRequest, `answer must be "yes" or "no"`)
		return
	}
	store.mu.Lock()
	st, ok := store.m[p[1]]
	pending := ok && st.pending != nil
	if pending {
		st.pending = nil
		st.op.State = "running"
		st.op.Result = nil
	}
	store.mu.Unlock()
	if !ok {
		apiError(w, http.StatusNotFound, codeNotFound, "no operation "+p[1])
		return
	}
	if !pending {
		apiError(w, http.StatusConflict, codeNoConfirm, "operation "+p[1]+" is not waiting for an answer")
		return
	}
	st.answer <- c.Answer == "yes"
	writeJSON(w, http.StatusAccepted, store.snapshot(st))
}

// serveLogs returns the log lines after the cursor; the cursor is the line
// count the client has seen ("" = the last page).
func serveLogs(w http.ResponseWriter, r *http.Request, p []string) {
	ws, ok := apiWorkspace(w, p[1])
	if !ok {
		return
	}
	s, err := apiSandbox(ws.Name)
	if err != nil {
		apiError(w, http.StatusNotFound, codeNotFound, err.Error())
		return
	}
	after := 0
	if a := r.URL.Query().Get("after"); a != "" {
		n, err := strconv.Atoi(a)
		if err != nil || n < 0 {
			apiError(w, http.StatusBadRequest, codeBadRequest, "after must be a cursor from a previous answer")
			return
		}
		after = n
	}
	lines, err := s.logLines()
	if err != nil {
		apiError(w, http.StatusConflict, codeFailed, core.Clean(err.Error()))
		return
	}
	if after > len(lines) {
		after = len(lines)
	}
	items := lines[after:]
	if len(items) > logPage {
		items = items[len(items)-logPage:]
	}
	writeJSON(w, http.StatusOK, LogPage{Items: items, Next: strconv.Itoa(len(lines))})
}

// decodeBody reads a JSON body with unknown fields refused; on a bad body it
// writes the answer and returns an error.
func decodeBody(w http.ResponseWriter, r *http.Request, v any) error {
	if r.Body == nil {
		return nil
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			apiError(w, http.StatusRequestEntityTooLarge, codeTooLarge, "request body over 64 KiB")
		} else {
			apiError(w, http.StatusBadRequest, codeBadRequest, "request body is not the JSON of this path: "+err.Error())
		}
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

// apiError writes the stable error shape. Messages go through core.Clean.
func apiError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, Error{Code: code, Message: core.Clean(msg)})
}

// apiSandbox is the workspace by name, without a terminal and without the
// current directory: the server never prompts (ADR 0096).
func apiSandbox(name string) (*Sandbox, error) {
	c, err := loadConfig()
	if err != nil {
		return nil, err
	}
	if c.Workspaces[name] == nil {
		return nil, fmt.Errorf("no workspace %q (zero workspace list lists them)", name)
	}
	return sandboxOf(c, name), nil
}
