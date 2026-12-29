package zero

import (
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestSocketPathNeedsRuntimeDir(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "")
	if _, err := SocketPath(); err == nil {
		t.Fatal("no XDG_RUNTIME_DIR must fail closed, not fall back")
	}
	t.Setenv("XDG_RUNTIME_DIR", "relative")
	if _, err := SocketPath(); err == nil {
		t.Fatal("a relative XDG_RUNTIME_DIR must fail closed")
	}
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	p, err := SocketPath()
	if err != nil || p != "/run/user/1000/zero/zero-cp.sock" {
		t.Fatalf("path = %q, %v", p, err)
	}
}

// TestListenSockModes: directory 0700, socket 0600.
func TestListenSockModes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "zero", "zero-cp.sock")
	l, err := listenSock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 || fi.Mode()&os.ModeSocket == 0 {
		t.Fatalf("socket mode = %v", fi.Mode())
	}
	di, _ := os.Stat(filepath.Dir(path))
	if di.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode = %v", di.Mode())
	}
}

// TestListenSockStale: an old socket of this user is replaced; a regular file
// at the path is never deleted.
func TestListenSockStale(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "zero-cp.sock")
	old, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	old.(*net.UnixListener).SetUnlinkOnClose(false)
	old.Close()
	l, err := listenSock(path)
	if err != nil {
		t.Fatalf("stale socket of this user must be replaced: %v", err)
	}
	l.Close()

	regular := filepath.Join(dir, "file")
	if err := os.WriteFile(regular, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := listenSock(regular); err == nil {
		t.Fatal("a regular file at the socket path must be refused")
	}
	if _, err := os.Stat(regular); err != nil {
		t.Fatal("the regular file must not be removed")
	}
}

// TestPeerOK: a connection from this process (same uid) is accepted.
func TestPeerOK(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.sock")
	l, err := listenSock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	done := make(chan bool, 1)
	go func() {
		c, err := l.Accept()
		if err != nil {
			done <- false
			return
		}
		defer c.Close()
		done <- peerOK(c)
	}()
	c, err := net.Dial("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if !<-done {
		t.Fatal("same-uid peer must be accepted")
	}
	if uid := os.Geteuid(); uid != syscall.Getuid() && uid == 0 {
		t.Log("running as root; uid check covered by the same-uid case")
	}
}

func TestRefusedOrigin(t *testing.T) {
	if !refusedOrigin("http://localhost:3000") {
		t.Fatal("any Origin must be refused")
	}
	if refusedOrigin("") || refusedOrigin("   ") {
		t.Fatal("no Origin is not refused")
	}
}

// TestListenSockRefusesLiveServer: a socket that answers is another zero-cp;
// listenSock refuses and leaves it alone.
func TestListenSockRefusesLiveServer(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(dir, "zero-cp.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := listenSock(sock); err == nil {
		t.Fatal("a live socket was taken over")
	}
	if _, err := os.Stat(sock); err != nil {
		t.Fatal("the live socket was removed")
	}
}

// TestServeSockFailureKeepsGate: a socket that cannot be made is logged and
// the API is not started; the gate's process must not panic on a nil listener.
// Without the guard in serve.go, apiServer(nil) panics in its goroutine.
func TestServeSockFailureKeepsGate(t *testing.T) {
	isolateHome(t)
	// a regular file where the socket's directory should be: listenSock fails
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "zero"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", dir)
	if _, err := listenSock(filepath.Join(dir, "zero", "zero-cp.sock")); err == nil {
		t.Fatal("listenSock did not fail; the test needs it to")
	}
	// no API is started: a nil listener would panic in apiServer, which
	// would kill the gate
	if startAPI() {
		t.Fatal("an API started on a socket that could not be made")
	}
}

// TestListenSockUmaskAndMode: the final socket is 0600 even when the process
// umask is wide open, and listenSock puts the umask back. The umask around
// net.Listen closes the window between create and chmod; that window is too
// short to observe from a test, so the umask itself is not mutation-checked
// here (the chmod is what the test pins). The restore is checked.
func TestListenSockUmaskAndMode(t *testing.T) {
	old := syscall.Umask(0o000)
	defer syscall.Umask(old)
	path := filepath.Join(t.TempDir(), "zero", "zero-cp.sock")
	l, err := listenSock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode with umask 0: %v, want 0600", fi.Mode().Perm())
	}
	// listenSock restored the umask it found: set it, call, and read back
	syscall.Umask(0o022)
	l2, err := listenSock(filepath.Join(t.TempDir(), "zero", "zero-cp.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l2.Close()
	if now := syscall.Umask(0o022); now != 0o022 {
		t.Fatalf("listenSock left the umask at %04o, want 0022", now)
	}
}

// TestListenSockKeepsProcessUmask: listenSock no longer changes the process
// umask (a process-wide change races other goroutines' file creation). The
// socket is still 0600 because the chmod sets it.
func TestListenSockKeepsProcessUmask(t *testing.T) {
	old := syscall.Umask(0o027)
	defer syscall.Umask(old)
	l, err := listenSock(filepath.Join(t.TempDir(), "zero", "zero-cp.sock"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if now := syscall.Umask(0o027); now != 0o027 {
		t.Fatalf("listenSock changed the process umask to %04o", now)
	}
}
