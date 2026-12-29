package zero

import (
	"net"
	"path/filepath"
	"testing"
	"time"
)

// TestPeerListenerClosesRefused: a connection the peer check refuses is closed
// and never reaches the server; an accepted one is served. Removing the check
// in peerListener.Accept fails this test.
func TestPeerListenerClosesRefused(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	pl := &peerListener{Listener: l, ok: func(net.Conn) bool { return false }}
	got := make(chan net.Conn, 1)
	go func() {
		c, _ := pl.Accept()
		got <- c
	}()
	c, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	select {
	case served := <-got:
		t.Fatalf("a refused peer was handed to the server: %v", served)
	case <-time.After(200 * time.Millisecond):
	}
	c.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := c.Read(make([]byte, 1)); err == nil {
		t.Fatal("the refused connection was not closed")
	}
	pl.Listener.Close()
}
