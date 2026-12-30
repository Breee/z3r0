package zero

import (
	"os"
	"testing"
)

// startTestAPI serves the real API on a socket in an isolated runtime dir, so
// a screen's client calls reach the same handlers zero-cp runs. The dir is
// short (unix socket paths are limited to about 108 bytes).
func startTestAPI(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "zr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	sock, err := SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	l, err := listenSock(sock)
	if err != nil {
		t.Fatal(err)
	}
	go apiServer(l)
	t.Cleanup(func() { l.Close() })
}
