package zero

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/ops"
	"github.com/Breee/z3r0/internal/policy"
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
	// codeImageRequired: the approved image is not prepared; the client
	// prepares it and sends it as imageRef (ADR 0096, addendum).
	codeImageRequired = "image_required"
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
// GET /v1/operations/{id} returns. The store is package ops.
type Operation = ops.Operation

// Result is the diff of a needs_confirmation operation, or the outcome of one
// that finished.
type Result = ops.Result

// LogPage answers GET /v1/workspaces/{id}/logs?after=<cursor>.
type LogPage struct {
	Items []string `json:"items"`
	Next  string   `json:"next"`
}

// Confirm is the body of POST /v1/operations/{id}/confirm.
type Confirm struct {
	Answer string `json:"answer"` // yes or no
}

// UpRequest is the body of POST /v1/workspaces/{id}/up. Runtime is a backend
// name from core.Runtimes or empty; MaxInputMiB 0 is the default limit.
// Policy is the policy a first run proposes (the client's choice); without it
// the server proposes the default. Approve is the --approve of the CLI: it
// accepts a widened policy and the first run without a question.
type UpRequest struct {
	Runtime     string    `json:"runtime"`
	Approve     bool      `json:"approve"`
	MaxInputMiB int64     `json:"maxInputMiB"`
	Policy      *PolicyOf `json:"policy"`
	// ImageRef is the image the sandbox is created from, prepared by the CLI
	// (PrepareImage) as the calling user. The server runs no podman itself: its
	// NoNewPrivileges unit cannot sudo to the gateway user (ADR 0096, item 5).
	ImageRef string `json:"imageRef"`
}

// store is the operations of this server (ADR 0096), in memory: the API
// depends on the interface, package ops holds the implementation.
var store ops.Operations = ops.New()

// wsLocks runs one operation at a time per workspace. A workspace's operation
// holds its own lock, and only that one: a question that waits for the user's
// answer holds the lock of its workspace and nobody else's. The
// workspace file lock (acquireLock) is the same rule across processes.
var (
	wsLocksMu sync.Mutex
	wsLocks   = map[string]*sync.Mutex{}
)

// wsMu is the in-process lock of one workspace.
func wsMu(name string) *sync.Mutex {
	wsLocksMu.Lock()
	defer wsLocksMu.Unlock()
	m := wsLocks[name]
	if m == nil {
		m = &sync.Mutex{}
		wsLocks[name] = m
	}
	return m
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
	{"POST", func(p []string) bool { return len(p) == 3 && p[0] == "workspaces" && p[2] == "rename" }, serveRename},
	{"GET", func(p []string) bool { return len(p) == 3 && p[0] == "workspaces" && p[2] == "logs" }, serveLogs},
	{"GET", func(p []string) bool { return len(p) == 1 && p[0] == "overview" }, serveOverview},
	{"GET", func(p []string) bool { return len(p) == 3 && p[0] == "workspaces" && p[2] == "status" }, serveStatus},
	{"GET", func(p []string) bool { return len(p) == 3 && p[0] == "workspaces" && p[2] == "details" }, serveDetails},
	{"GET", func(p []string) bool { return len(p) == 3 && p[0] == "workspaces" && p[2] == "activity" }, serveActivity},
	{"GET", func(p []string) bool { return len(p) == 3 && p[0] == "workspaces" && p[2] == "first-run" }, serveFirstRun},
	{"POST", func(p []string) bool {
		return len(p) == 4 && p[0] == "workspaces" && p[2] == "first-run" && p[3] == "preview"
	}, servePreview},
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
	apiError(w, http.StatusNotFound, codeNotFound, "no workspace "+id+" (zero workspace ls lists them)")
	return WorkspaceInfo{}, false
}

// serveStart starts up, down or rm as an operation and answers 202. up takes
// an UpRequest; down and rm take no body.
func serveStart(w http.ResponseWriter, r *http.Request, p []string) {
	ws, ok := apiWorkspace(w, p[1])
	if !ok {
		return
	}
	s, err := apiSandbox(ws.Name)
	if err != nil {
		apiError(w, http.StatusNotFound, codeNotFound, err.Error())
		return
	}
	kind := p[2]
	var req UpRequest
	if kind == "up" {
		if err := decodeBody(w, r, &req); err != nil {
			return
		}
		if err := checkUp(&req); err != nil {
			apiError(w, http.StatusBadRequest, codeBadRequest, err.Error())
			return
		}
	} else if err := decodeBody(w, r, &struct{}{}); err != nil {
		return
	}
	op := store.Start(ws.ID, kind, func(ask func(string, []string) bool, out io.Writer) error {
		mu := wsMu(ws.Name)
		mu.Lock()
		defer mu.Unlock()
		s.prog = newProgressSink(out)
		return runKind(s, kind, req, ask, out)
	})
	writeJSON(w, http.StatusAccepted, op)
}

// RenameRequest is the body of POST /v1/workspaces/{id}/rename.
type RenameRequest struct {
	Name string `json:"name"`
}

// serveRename renames a workspace. The ID stays, and so do its state and its
// sandbox (ADR 0077); the name in the config and the ID map change. It takes
// the same lock as an operation, so it never runs beside one. A workspace
// renamed by hand in the config (the ID map still has the old name) is
// answered here too: the path names the ID, and renameWorkspace moves the
// mapping.
func serveRename(w http.ResponseWriter, r *http.Request, p []string) {
	var req RenameRequest
	if err := decodeBody(w, r, &req); err != nil {
		return
	}
	if req.Name == "" {
		apiError(w, http.StatusBadRequest, codeBadRequest, "name is the new name of the workspace")
		return
	}
	c, err := loadConfig()
	if err != nil {
		apiError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	old := ""
	for n := range c.IDs {
		if workspace.Lookup(c.IDs, n) == p[1] {
			old = n
		}
	}
	if old == "" {
		apiError(w, http.StatusNotFound, codeNotFound, "no workspace "+p[1]+" (zero workspace ls lists them)")
		return
	}
	// the lock is keyed by the name the operations use (serveStart): the ID
	// is only known here after the lookup, so no lock entry exists for an
	// unknown ID
	mu := wsMu(old)
	mu.Lock()
	defer mu.Unlock()
	if err := renameWorkspace(c, old, req.Name); err != nil {
		apiError(w, http.StatusConflict, codeConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, WorkspaceInfo{ID: p[1], Name: req.Name, Owner: "local"})
}

// checkUp refuses a request the sandbox cannot use.
func checkUp(req *UpRequest) error {
	if req.Runtime != "" && !slices.Contains(core.Runtimes, req.Runtime) {
		return fmt.Errorf("runtime %q is not one of %s", req.Runtime, strings.Join(core.Runtimes, ", "))
	}
	if req.MaxInputMiB < 0 {
		return errors.New("maxInputMiB cannot be negative")
	}
	// MiB to bytes must not overflow int64; a limit above maxInputMiBLimit is
	// refused, not clamped (a clamp would hide what the user asked for).
	if req.MaxInputMiB > maxInputMiBLimit {
		return fmt.Errorf("maxInputMiB is at most %d", maxInputMiBLimit)
	}
	if req.Policy != nil {
		if err := policy.CheckChosenCaps(req.Policy.Capabilities); err != nil {
			return err
		}
		for _, h := range req.Policy.Allow {
			if !policy.HostRe.MatchString(h) {
				return fmt.Errorf("%q is not a host name", h)
			}
		}
	}
	return nil
}

// runKind is the work of one operation. A question (first run, widened
// policy) stops it in needs_confirmation until the answer comes (ops.Store.ask).
func runKind(s *Sandbox, kind string, req UpRequest, ask func(string, []string) bool, out io.Writer) error {
	switch kind {
	case "up":
		return s.upAsk(req, ask, out)
	case "down":
		return s.Pause(out)
	case "rm":
		return s.rmAsk(ask, out)
	}
	return errors.New("no such operation " + kind)
}

// upAsk runs up under the workspace lock, as the CLI's Up does. A first run
// and each widened stop asks once; a yes covers that one run only.
func (s *Sandbox) upAsk(req UpRequest, ask func(string, []string) bool, out io.Writer) error {
	lk, err := s.acquireLock()
	if err != nil {
		return err
	}
	defer lk.release()
	defer func() { s.decision = nil }()
	s.Approve = req.Approve
	s.MaxInput = req.MaxInputMiB << 20
	s.WantRuntime = req.Runtime
	// The client may send the reference it prepared, but never a different one:
	// a sent imageRef must be the approved image for this workspace (ADR 0096).
	if req.ImageRef != "" {
		if err := s.checkSentRef(req.ImageRef); err != nil {
			return err
		}
	}
	s.preImage = req.ImageRef
	// An image the user has not approved is asked for first. After the yes the
	// server does not build or pull: an approved image with no imageRef is
	// answered as image_required, and the client prepares it and sends it.
	// The approval is checked whether or not the caller sent a reference: a
	// sent imageRef is a prepared image, not a yes (ADR 0096).
	if s.needsImagePrep() {
		if _, err := s.imageIfApproved(true); err != nil {
			if !errors.As(err, new(*needsConfirm)) {
				return err
			}
			if !ask(ops.Widen, needsLines(err)) {
				return errNotConfirmed
			}
			s.decision = &decision{ShownHash: needsHash(err), FromHash: needsFrom(err)}
			if err := s.recordImageApproval(); err != nil {
				return err
			}
		}
		if req.ImageRef == "" {
			return errImageRequired
		}
	}
	if err := checkRepoCommits(s.repos()); err != nil {
		return err
	}
	if err := s.resolveRuntime(); err != nil {
		return err
	}
	if err := s.firstRunAsk(req.Policy, ask); err != nil {
		return err
	}
	for {
		_, err := sandboxUp(s, out)
		var need *needsConfirm
		if !errors.As(err, &need) {
			return err
		}
		if !ask(ops.Widen, need.Widens) {
			return errNotConfirmed
		}
		s.decision = &decision{ShownHash: need.ShownHash, FromHash: need.FromHash}
	}
}

var errNotConfirmed = errors.New("not confirmed: nothing changed")

// errImageRequired ends an up whose approved image was not sent: the client
// prepares it (PrepareImage) and sends it as imageRef. The server builds and
// pulls nothing (ADR 0096, addendum).
var errImageRequired = &imageRequired{}

type imageRequired struct{}

// ErrorCode is the code of the failed operation (ops.Error.Code).
func (*imageRequired) ErrorCode() string { return codeImageRequired }

func (*imageRequired) Error() string {
	return "the image is approved but not prepared: the client prepares it and sends imageRef"
}

// maxInputMiBLimit is the largest input limit a request may ask for: 1 TiB.
// Shifted by 20 it still fits int64.
const maxInputMiBLimit = 1 << 20

// rmSandbox deletes the sandbox of a workspace the user has said yes to. A
// test replaces it, as sandboxUp is replaced.
var rmSandbox = func(s *Sandbox, out io.Writer) error { return s.Rm(out, true) }

// rmAsk removes the sandbox only after the user's yes. The question shows what
// only the sandbox holds (the unpushed summary); no answer is no.
func (s *Sandbox) rmAsk(ask func(string, []string) bool, out io.Writer) error {
	un := s.unpushed()
	if !ask(ops.Rm, []string{"unpushed: " + un}) {
		return errNotConfirmed
	}
	return rmSandbox(s, out)
}

// sandboxUp is the sandbox work of up. A test replaces it with a fake (no
// sandbox service here); the questions and the socket around it are real.
var sandboxUp = func(s *Sandbox, out io.Writer) (int, error) { return s.up(out) }

// serveOp answers the operation by its ID.
func serveOp(w http.ResponseWriter, _ *http.Request, p []string) {
	op, ok := store.Get(p[1])
	if !ok {
		apiError(w, http.StatusNotFound, codeNotFound, "no operation "+p[1])
		return
	}
	writeJSON(w, http.StatusOK, op)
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
	switch err := store.Confirm(p[1], c.Answer == "yes"); {
	case errors.Is(err, ops.ErrUnknown):
		apiError(w, http.StatusNotFound, codeNotFound, "no operation "+p[1])
	case errors.Is(err, ops.ErrNotWaiting):
		apiError(w, http.StatusConflict, codeNoConfirm, "operation "+p[1]+" is not waiting for an answer")
	default:
		op, _ := store.Get(p[1])
		writeJSON(w, http.StatusAccepted, op)
	}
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
	if r.Body == nil || r.Body == http.NoBody {
		return nil
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	err := d.Decode(v)
	if err == nil {
		// one JSON value and nothing after it (whitespace is fine)
		var extra any
		if e := d.Decode(&extra); !errors.Is(e, io.EOF) {
			err = errors.New("unexpected data after the JSON value")
			if e != nil {
				err = e
			}
		}
	}
	if err != nil && !errors.Is(err, io.EOF) {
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
		return nil, fmt.Errorf("no workspace %q (zero workspace ls lists them)", name)
	}
	return sandboxOf(c, name), nil
}
