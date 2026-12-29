package zero

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestSocketIntegration runs the real server on a real socket and checks what
// ADR 0096 promises: the same user gets 200, a browser Origin gets 403, the
// socket is 0600, and a body over the limit is refused on a real route.
func TestSocketIntegration(t *testing.T) {
	isolateHome(t)
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	sock := filepath.Join(dir, "zero", "zero-cp.sock")
	l, err := listenSock(sock)
	if err != nil {
		t.Fatal(err)
	}
	go apiServer(l)
	defer l.Close()

	fi, err := os.Stat(sock)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode: %v %v", fi, err)
	}
	di, err := os.Stat(filepath.Dir(sock))
	if err != nil || di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode: %v %v", di, err)
	}

	hc := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}}
	get := func(origin string) (int, string) {
		req, _ := http.NewRequest("GET", "http://zero-cp/v1/health", nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := hc.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get(""); code != 200 || !strings.Contains(body, "apiVersion") {
		t.Fatalf("same user: %d %s", code, body)
	}
	if code, _ := get("http://evil.example"); code != 403 {
		t.Fatalf("browser origin: %d, want 403", code)
	}
	big := strings.NewReader(`{"answer":"` + strings.Repeat("x", apiBodyLimit) + `"}`)
	req, _ := http.NewRequest("POST", "http://zero-cp/v1/operations/op-x/confirm", big)
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("body over the limit: %d, want 413", resp.StatusCode)
	}
}
