package zero

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

// The API of zero-cp (ADR 0096): HTTP over the user's Unix socket. Each
// operation is a thin call into the same function the CLI uses; the CLI and TUI
// are clients of this API.

const apiBodyLimit = 64 << 10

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
	return srv.Serve(&peerListener{l})
}

// peerListener drops every connection whose peer is not this user.
type peerListener struct{ net.Listener }

func (p *peerListener) Accept() (net.Conn, error) {
	for {
		c, err := p.Listener.Accept()
		if err != nil {
			return nil, err
		}
		if peerOK(c) {
			return c, nil
		}
		c.Close()
	}
}

func apiHandler(w http.ResponseWriter, r *http.Request) {
	if refusedOrigin(r.Header.Get("Origin")) {
		apiError(w, http.StatusForbidden, "requests from a browser are refused; the API is for zero's own client")
		return
	}
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, apiBodyLimit)
	}
	name, op, ok := apiRoute(r.URL.Path)
	if !ok {
		apiError(w, http.StatusNotFound, "no such operation; see docs/api/openapi.yaml")
		return
	}
	want := map[string]string{"status": "GET", "logs": "GET", "connect": "GET", "up": "POST", "down": "POST", "rm": "POST"}[op]
	if r.Method != want {
		w.Header().Set("Allow", want)
		apiError(w, http.StatusMethodNotAllowed, "this operation takes "+want)
		return
	}
	if err := validName(name); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	var ub upBody
	if op == "up" || op == "rm" {
		var err error
		if ub, err = apiUpBody(w, r); err != nil {
			return
		}
	}
	s, err := apiSandbox(name)
	if err != nil {
		apiError(w, http.StatusNotFound, err.Error())
		return
	}
	var out bytes.Buffer
	switch op {
	case "status":
		err = s.Status(&out)
	case "up":
		err = apiUp(w, s, ub, &out)
	case "down":
		err = s.Pause(&out)
	case "rm":
		err = apiRm(w, s, ub, &out)
	case "logs":
		err = s.Logs(&out, false)
	case "connect":
		err = apiConnect(s, &out)
	default:
		err = fmt.Errorf("%s is not on the API yet", op)
	}
	if errors.Is(err, errHandled) {
		return
	}
	if err != nil {
		apiError(w, http.StatusConflict, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(out.Bytes())
}

// upBody is what the client sends to up and rm: the approval record it got
// back from an earlier refusal, and for rm the user's confirmation.
type upBody struct {
	Approval string `json:"approval"`
	Confirm  bool   `json:"confirm"`
}

// apiUpBody reads the body of up; on a bad body it writes the answer and
// returns errHandled.
func apiUpBody(w http.ResponseWriter, r *http.Request) (upBody, error) {
	var b upBody
	if r.Body == nil || r.ContentLength == 0 {
		return b, nil
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil && !errors.Is(err, io.EOF) {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			apiError(w, http.StatusRequestEntityTooLarge, "request body over 64 KiB")
		} else {
			apiError(w, http.StatusBadRequest, "request body is not JSON with the field approval")
		}
		return b, errHandled
	}
	return b, nil
}

// apiUp runs up for the workspace. A widened policy without a valid record is
// answered 409 with the record to show; the server does not prompt (ADR 0096).
func apiUp(w http.ResponseWriter, s *Sandbox, b upBody, out io.Writer) error {
	s.approvalID = b.Approval
	lk, err := s.acquireLock()
	if err != nil {
		return err
	}
	defer lk.release()
	if _, err := s.up(out); err != nil {
		var need *NeedsApproval
		if errors.As(err, &need) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "approval": need.Approval})
			return errHandled
		}
		return err
	}
	return nil
}

// errHandled marks an answer already written to the client.
var errHandled = errors.New("answered")

// apiRoute splits /v1/workspaces/{name}/{op}.
func apiRoute(p string) (name, op string, ok bool) {
	rest, ok := strings.CutPrefix(p, "/v1/workspaces/")
	if !ok {
		return "", "", false
	}
	name, op, ok = strings.Cut(rest, "/")
	if !ok || name == "" || op == "" || strings.Contains(op, "/") {
		return "", "", false
	}
	switch op {
	case "status", "logs", "connect", "up", "down", "rm":
		return name, op, true
	}
	return "", "", false
}

// validName refuses names that could leave their directory.
func validName(n string) error {
	if n == "" || n == "." || strings.Contains(n, "..") || strings.ContainsAny(n, "/\x00") {
		return errors.New("invalid workspace name")
	}
	return nil
}

func apiError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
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

// apiRm deletes the sandbox only when the client sends confirm: the user's
// answer to the question is the client's, not the server's (ADR 0096). Without
// it the answer is the list of unpushed work, and nothing is deleted.
func apiRm(w http.ResponseWriter, s *Sandbox, b upBody, out io.Writer) error {
	if !b.Confirm {
		fmt.Fprintf(out, "unpushed: %s\n", s.unpushed())
		return errors.New("not removed: nothing changed; send confirm to remove the workspace and its sandbox")
	}
	return s.Rm(out, true)
}

// apiConnect is how a client attaches to the sandbox: the ssh host alias and
// the directory. The client makes the connection; the server never opens a
// terminal (ADR 0096).
func apiConnect(s *Sandbox, out io.Writer) error {
	if !s.exists() {
		return s.errNoSandbox()
	}
	fmt.Fprintf(out, "host %s\nconfig %s\ndir %s\n", s.Host, s.path("ssh.conf"), s.Dir)
	return nil
}
