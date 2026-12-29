package zero

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"
)

// The client side of the API (ADR 0096): the CLI and the TUI call the
// zero-cp socket and print what it answers. They never run zero as a child.

// apiCall sends one request to the socket and returns the body. A 409 with an
// approval record is returned as *NeedsApproval.
func apiCall(method, op, name string, body any) (string, error) {
	sock, err := SocketPath()
	if err != nil {
		return "", err
	}
	hc := &http.Client{
		Timeout: 10 * time.Minute,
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
			return "", err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "http://zero-cp/v1/workspaces/"+name+"/"+op, rd)
	if err != nil {
		return "", err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("zero-cp is not answering on %s: start it: systemctl --user start zero-cp (or zero up)", sock)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusConflict {
		var a struct {
			Error    string    `json:"error"`
			Approval *Approval `json:"approval"`
		}
		if json.Unmarshal(b, &a) == nil && a.Approval != nil {
			return "", &NeedsApproval{Approval: a.Approval}
		}
	}
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return "", fmt.Errorf("%s", e.Error)
		}
		return "", fmt.Errorf("%s %s: %s", method, op, resp.Status)
	}
	return string(b), nil
}
