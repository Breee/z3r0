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
	"time"
)

// The client side of the API (ADR 0096): the CLI and the TUI call zero-cp over
// the socket. They never run zero as a child for these operations.

// apiDo sends one request and decodes the answer into out (nil = discard).
// A failed answer is returned as *Error.
func apiDo(method, path string, body, out any) (int, error) {
	sock, err := SocketPath()
	if err != nil {
		return 0, err
	}
	hc := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sock)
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
	if err != nil {
		return 0, fmt.Errorf("zero-cp is not running (no answer on %s); start it: systemctl --user start %s", sock, serveUnit)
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
			return resp.StatusCode, fmt.Errorf("zero-cp answered with what this zero does not read: restart zero-cp")
		}
	}
	return resp.StatusCode, nil
}

// Error is an error answer of the API.
func (e *Error) Error() string { return e.Message }

// apiHealth checks that the server speaks this client's API version. A
// different version is refused: the server must be restarted.
func apiHealth() error {
	var h Health
	if _, err := apiDo("GET", "/v1/health", nil, &h); err != nil {
		return err
	}
	if h.APIVersion != APIVersion {
		return fmt.Errorf("zero-cp speaks API %s, this zero speaks %s: restart zero-cp (systemctl --user restart zero-cp)", h.APIVersion, APIVersion)
	}
	return nil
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
	return "", fmt.Errorf("no workspace %q (zero workspace list lists them)", name)
}

// runOp starts an operation and waits for its end. ask is called when the
// operation needs the user's answer: it returns the answer, and no answer is
// no. progress is called with each new progress line.
func runOp(id string, ask func(Operation) bool, progress func(string)) (Operation, error) {
	seen := 0
	for {
		var op Operation
		if _, err := apiDo("GET", "/v1/operations/"+id, nil, &op); err != nil {
			return op, err
		}
		for ; seen < len(op.Progress); seen++ {
			progress(op.Progress[seen])
		}
		switch op.State {
		case "succeeded":
			return op, nil
		case "failed":
			return op, errors.New(op.Error.Message)
		case "cancelled":
			return op, errors.New("cancelled")
		case "needs_confirmation":
			ans := "no"
			if ask(op) {
				ans = "yes"
			}
			if _, err := apiDo("POST", "/v1/operations/"+id+"/confirm", Confirm{Answer: ans}, nil); err != nil {
				return op, err
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// startOp starts up, down or rm for the workspace name and returns the
// operation ID.
func startOp(kind, name string) (string, error) {
	id, err := workspaceID(name)
	if err != nil {
		return "", err
	}
	var op Operation
	if _, err := apiDo("POST", "/v1/workspaces/"+id+"/"+kind, nil, &op); err != nil {
		return "", err
	}
	return op.ID, nil
}

// actionFn runs one operation of the API for a workspace name. The CLI and the
// TUI call it; tests replace it. ask answers a needs_confirmation stop.
var actionFn = doAction

// Action runs up, down or rm through the API and returns its last line.
func Action(kind, name string, ask func(Operation) bool, progress func(string)) (string, error) {
	return actionFn(kind, name, ask, progress)
}

func doAction(kind, name string, ask func(Operation) bool, progress func(string)) (string, error) {
	if err := apiHealth(); err != nil {
		return "", err
	}
	id, err := startOp(kind, name)
	if err != nil {
		return "", err
	}
	op, err := runOp(id, ask, progress)
	if err != nil {
		return "", err
	}
	if op.Result != nil {
		return op.Result.Text, nil
	}
	return "done", nil
}
