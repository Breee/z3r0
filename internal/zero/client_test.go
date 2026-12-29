package zero

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// TestClientRoundTripOverSocket: a client call reaches the API over the real
// Unix socket and gets its answer; no TCP listener is involved.
func TestClientRoundTripOverSocket(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	sock := filepath.Join(dir, "zero", "zero-cp.sock")
	l, err := listenSock(sock)
	if err != nil {
		t.Fatal(err)
	}
	go apiServer(l)
	defer l.Close()

	// an unknown workspace: the server answers 404 with its message
	_, err = apiCall("GET", "status", "nobody", nil)
	if err == nil || !strings.Contains(err.Error(), "no workspace") {
		t.Fatalf("status of an unknown workspace: %v", err)
	}
	// a route that does not exist
	if _, err := apiCall("GET", "nope", "a", nil); err == nil {
		t.Fatal("an unknown operation must fail")
	}
}

// TestClientNoServerFailsClosed: without zero-cp the client says how to start
// it; it does not fall back to running a command.
func TestClientNoServerFailsClosed(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	_, err := apiCall("GET", "status", "a", nil)
	if err == nil || !strings.Contains(err.Error(), "not answering") {
		t.Fatalf("no server: %v", err)
	}
	var need *NeedsApproval
	if errors.As(err, &need) {
		t.Fatal("no server is not an approval")
	}
}
