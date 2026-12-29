package zero

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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
	s, err := apiSandbox(name)
	if err != nil {
		apiError(w, http.StatusNotFound, err.Error())
		return
	}
	var out bytes.Buffer
	switch op {
	case "status":
		err = s.Status(&out)
	default:
		err = fmt.Errorf("%s is not on the API yet", op)
	}
	if err != nil {
		apiError(w, http.StatusConflict, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write(out.Bytes())
}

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
