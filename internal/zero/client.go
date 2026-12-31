package zero

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"
)

// The client side of the API (ADR 0096): the CLI and the TUI call zero-cp over
// the socket. They never run zero as a child for these operations.

// isConnReset reports a connection cut before any answer: the peer closed it
// (EOF or reset) or a write hit a closed socket. A timeout is not this.
func isConnReset(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return false
	}
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

// apiTimeout bounds one request to zero-cp; a variable so a test can shorten it.
var apiTimeout = 30 * time.Second

// errNoAnswer is the error of a request zero-cp did not answer at all. The
// error text is the reason only; apiDo adds the hint to start zero-cp.
var errNoAnswer = errors.New("no answer from zero-cp")

// apiDo sends one request and decodes the answer into out (nil = discard).
// A failed answer is returned as *Error. Every request except the health probe
// first checks that zero-cp runs this build (see checkHealth): reads and
// writes alike, so no CLI or TUI call reaches a zero-cp of another build.
func apiDo(method, path string, body, out any) (int, error) {
	if path != "/v1/health" {
		if err := buildCheck(); err != nil {
			return 0, err
		}
	}
	return apiDoRaw(method, path, body, out)
}

// buildCheck asks zero-cp for its build before each request and refuses a
// different one. Nothing is cached: a restarted zero-cp is accepted at once,
// and each call costs one extra local socket request.
func buildCheck() error {
	var h Health
	if _, err := apiDoRaw("GET", "/v1/health", nil, &h); err != nil {
		return err
	}
	return checkHealth(h)
}

// apiDoRaw is apiDo without the build check: the health probe and doctor use it.
func apiDoRaw(method, path string, body, out any) (int, error) {
	sock, err := SocketPath()
	if err != nil {
		return 0, err
	}
	hc := &http.Client{
		Timeout: apiTimeout,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				c, err := d.DialContext(ctx, "unix", sock)
				if err != nil {
					// no socket, or nothing listening: zero-cp is not up
					return nil, fmt.Errorf("%w: %v", errNoAnswer, err)
				}
				return c, nil
			},
		},
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "http://zero-cp"+path, rd)
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil && isConnReset(err) {
		if method != "GET" {
			// a cut POST may have reached zero-cp and started the work: never
			// retried, and not reported as "not running"
			return 0, fmt.Errorf("%s %s: the connection was cut; the request may have been done, check before you run it again: %w", method, path, err)
		}
		// the connection was cut before any answer: zero-cp went away mid-request
		err = fmt.Errorf("%w: %v", errNoAnswer, err)
	}
	if err != nil {
		if errors.Is(err, errNoAnswer) {
			return 0, fmt.Errorf("%w: zero-cp is not running on %s; start it: systemctl --user start %s", errNoAnswer, sock, serveUnit)
		}
		// zero-cp answered late or not at all after the connection: not a
		// dead socket, so it is not retried
		return 0, fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e Error
		if json.Unmarshal(b, &e) == nil && e.Message != "" {
			return resp.StatusCode, &e
		}
		return resp.StatusCode, fmt.Errorf("%s %s: %s", method, path, resp.Status)
	}
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			return resp.StatusCode, fmt.Errorf("zero-cp answered with what this zero does not read: %s", replaceCommand())
		}
	}
	return resp.StatusCode, nil
}

// Error is an error answer of the API.
func (e *Error) Error() string { return e.Message }

// checkHealth refuses a zero-cp of another API version or build. The CLI never
// restarts zero-cp: a restart kills the operations it runs, and a second build
// on the same socket would restart it on every call. The error names the
// command the user runs. Dev builds without git information all report the
// same version, so a changed dev build is not detected (see the install docs).
func checkHealth(h Health) error {
	if h.APIVersion != APIVersion {
		return fmt.Errorf("zero-cp speaks API %s, this zero speaks %s: %s", h.APIVersion, APIVersion, replaceCommand())
	}
	if h.ZeroVersion != Version() {
		return fmt.Errorf("zero-cp runs build %q, this zero is %q: %s", h.ZeroVersion, Version(), replaceCommand())
	}
	return nil
}

// replaceCommand is the fix for a zero-cp that is not this build, as the
// user reads it. `sudo zero install` restarts the login user's zero-cp when it
// has a user session bus (install.sh), and then starts it if it is not
// running. Without a bus, install only prints the command to run as the user.
// A detached zero-cp (no unit) is stopped by hand, then sudo zero install
// installs the unit and starts it, with a bus.
func replaceCommand() string {
	if _, err := core.Sh("systemctl", "--user", "cat", serveUnit); err == nil {
		return "run: sudo zero install (it restarts zero-cp; without a user session bus, run as your user: systemctl --user restart zero-cp)"
	}
	return "run: pkill -x zero-cp, then sudo zero install (it installs zero-cp as a user unit and starts it; without a user session bus, run as your user: systemctl --user start zero-cp)"
}

// workspaceID finds the ID of a workspace by its name, through the list.
func workspaceID(name string) (string, error) {
	var l struct {
		Items []WorkspaceInfo `json:"items"`
	}
	if _, err := apiDo("GET", "/v1/workspaces", nil, &l); err != nil {
		return "", err
	}
	for _, w := range l.Items {
		if w.Name == name {
			return w.ID, nil
		}
	}
	return "", fmt.Errorf("no workspace %q (zero workspace ls lists them)", name)
}

// startOp starts up, down or rm for the workspace name with body (an
// UpRequest for up, nil otherwise) and returns the operation as it is now.
func startOp(kind, name string, body any) (Operation, error) {
	id, err := workspaceID(name)
	if err != nil {
		return Operation{}, err
	}
	var op Operation
	if _, err := apiDo("POST", "/v1/workspaces/"+id+"/"+kind, body, &op); err != nil {
		return Operation{}, err
	}
	return op, nil
}

// errOpGone is the error of an operation zero-cp no longer has: it restarted
// (operations live in its memory), or the operation ended long ago.
var errOpGone = errors.New("operation is gone:")

// pollOp reads the operation once.
func pollOp(id string) (Operation, error) {
	var op Operation
	code, err := apiDo("GET", "/v1/operations/"+id, nil, &op)
	if code == http.StatusNotFound {
		return op, fmt.Errorf("%w %s: zero-cp restarted, or it ended long ago; run: zero -w NAME workspace inspect", errOpGone, id)
	}
	return op, err
}

// answerOp gives the user's answer to a question of an operation.
func answerOp(id string, yes bool) error {
	ans := "no"
	if yes {
		ans = "yes"
	}
	_, err := apiDo("POST", "/v1/operations/"+id+"/confirm", Confirm{Answer: ans}, nil)
	return err
}

// opEnd is the error of an operation that did not succeed, or nil.
func opEnd(op Operation) error {
	switch op.State {
	case "failed":
		if op.Error != nil {
			return errors.New(op.Error.Message)
		}
		return errors.New("failed")
	case "cancelled":
		return errors.New("cancelled")
	}
	return nil
}

// runOp waits for an operation to end. ask answers each question the
// operation asks (a no is the answer when it returns false); progress gets
// each new progress line.
func runOp(op Operation, ask func(Operation) bool, progress func(string)) (Operation, error) {
	if progress == nil {
		progress = func(string) {} // the TUI's background actions pass none
	}
	seen := 0
	for {
		for ; seen < len(op.Progress); seen++ {
			progress(op.Progress[seen])
		}
		if op.State == "succeeded" || opEnd(op) != nil {
			return op, opEnd(op)
		}
		if op.State == "needs_confirmation" {
			if err := answerOp(op.ID, askInterruptible(op, ask)); err != nil {
				return op, err
			}
		}
		time.Sleep(300 * time.Millisecond)
		var err error
		if op, err = pollWithRetry(op.ID, progress); err != nil {
			return op, err
		}
	}
}

// pollRetries is how many times a poll is retried when zero-cp does not answer
// at all (a restart, or the socket gone for a moment): about 6 s in all. The
// operation keeps running on zero-cp meanwhile; a later poll reads it.
var pollRetries = 20

// pollWithRetry reads the operation, retrying while zero-cp does not answer.
// An answer with an error (404, 500) is not retried.
func pollWithRetry(id string, progress func(string)) (Operation, error) {
	for try := 0; ; try++ {
		op, err := pollOp(id)
		if !errors.Is(err, errNoAnswer) {
			return op, err
		}
		if try == pollRetries {
			return op, fmt.Errorf("%w; operation %s keeps running there and ends on its own, it is not started again; read the workspace with: zero -w NAME workspace inspect", errNoAnswer, id)
		}
		if try == 0 {
			progress("connection to zero-cp lost; retrying")
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// askInterruptible asks the question. Ctrl-C while it is open answers No (the
// safe default: the widening or removal does not happen) and says so; the
// operation itself is the server's and ends there with that answer (#402).
func askInterruptible(op Operation, ask func(Operation) bool) bool {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	ans := make(chan bool, 1)
	go func() { ans <- ask(op) }()
	select {
	case yes := <-ans:
		return yes
	case <-sig:
		fmt.Fprintln(os.Stderr, "interrupted: the question is answered no; the operation continues on zero-cp and ends with that answer")
		return false
	}
}

// actionFn runs one operation of the API for a workspace name. The CLI and the
// TUI call it; tests replace it. ask answers a question; the body is the
// request of up (nil for down and rm).
var actionFn = doAction

// Action runs up, down or rm through the API and returns its last line.
func Action(kind, name string, body any, ask func(Operation) bool, progress func(string)) (string, error) {
	return actionFn(kind, name, body, ask, progress)
}

func doAction(kind, name string, body any, ask func(Operation) bool, progress func(string)) (string, error) {
	op, err := startOp(kind, name, body)
	if err != nil {
		return "", err
	}
	op, err = runOp(op, ask, progress)
	if err == nil {
		return resultLine(op), nil
	}
	// The approved image was not sent (image_required): the client prepares it
	// and sends the up again with imageRef. Only an up has an image, and the
	// resend is made once.
	if kind == "up" && op.Error != nil && op.Error.Code == codeImageRequired {
		req, ok := body.(UpRequest)
		if !ok {
			return "", err
		}
		ref, perr := PrepareImage(name)
		if perr != nil {
			return "", perr
		}
		req.ImageRef = ref
		return doAction(kind, name, req, ask, progress)
	}
	return "", err
}

// resultLine is the last line of a finished operation for the caller to print.
// The server's last progress line is the result text (ops.finish), and the
// progress callback has printed it already, so it is returned only when the
// caller has not seen it: an empty return means "print nothing more".
func resultLine(op Operation) string {
	if op.Result == nil || op.Result.Text == "" {
		return "done"
	}
	if n := len(op.Progress); n > 0 && op.Progress[n-1] == op.Result.Text {
		return ""
	}
	return op.Result.Text
}

// ResolveWorkspace picks the workspace a command acts on: the name from -w, or
// the one here; with create, a new workspace is made from the git repo around
// the current directory when none is here. It adopts the repo, saves the
// config and creates no sandbox: the operation does that through the API.
func ResolveWorkspace(flag string, create bool) (string, error) {
	c, err := loadConfig()
	if err != nil {
		return "", err
	}
	dir, err := selectDir()
	if err != nil {
		return "", err
	}
	top := gitTop()
	changed := false
	created := false
	if flag == "" && create && len(c.At(dir)) == 0 {
		if top == "" {
			return "", fmt.Errorf("no workspace here: run zero up in a git repository, or name one with -w NAME (zero workspace ls lists them)")
		}
		name := workspace.Name(filepath.Base(top))
		if name == "" || c.Workspaces[name] != nil {
			return "", fmt.Errorf("cannot make a workspace for %s; use zero -w NAME workspace create PATH", top)
		}
		c.AddLocal(name, &workspace.Workspace{Directories: []string{top}})
		flag, changed, created = name, true, true
	}
	name, err := selectWorkspace(c, flag, dir, os.Stdin, os.Stdout)
	if err != nil {
		return "", err
	}
	if c.Workspaces[name] == nil {
		return "", fmt.Errorf("no workspace %q (zero workspace ls lists them)", name)
	}
	if changed {
		if err := c.Save(); err != nil {
			return "", err
		}
	}
	if create {
		if err := ensureID(c, name, created); err != nil {
			return "", err
		}
	}
	return name, nil
}

// renameAPI renames workspace name to to through the API (ADR 0096); the ID,
// the state and the sandbox stay.
func renameAPI(name, to string) error {
	// the ID comes from the ID map (ADR 0077), not the list: a workspace
	// renamed by hand is only in the map under its old name
	id := workspace.Lookup(mustIDs(), name)
	if id == "" {
		return fmt.Errorf("no workspace %q (zero workspace ls lists them)", name)
	}
	_, err := apiDo("POST", "/v1/workspaces/"+id+"/rename", RenameRequest{Name: to}, nil)
	return err
}

// mustIDs reads the ID map; a read error leaves it empty, so the rename is
// refused with the name not found.
func mustIDs() map[string]string {
	ids, err := workspace.IDs()
	if err != nil {
		return map[string]string{}
	}
	return ids
}

// RenameWorkspace is zero -w OLD workspace rename NEW for the CLI and the TUI.
var RenameWorkspace = renameAPI

// InWorkspaceDir reports whether the current directory is one of the
// workspace's own directories (or inside one). A bare `zero opencode` acts on
// the workspace here only in that case (select.go).
func InWorkspaceDir(name string) bool {
	c, err := loadConfig()
	if err != nil || c.Workspaces[name] == nil {
		return false
	}
	dir, err := selectDir()
	if err != nil {
		return false
	}
	for _, d := range c.Workspaces[name].Directories {
		if dir == d || strings.HasPrefix(dir, d+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}
