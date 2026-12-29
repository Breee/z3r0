package zero

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// The API socket (ADR 0096): $XDG_RUNTIME_DIR/zero/zero-cp.sock. The directory
// is 0700 and the socket 0600, so only the login user can connect; the peer
// uid is checked on every connection as well. No TCP listener serves the API.

// SocketPath is where zero-cp listens and where the CLI and TUI connect.
// It fails closed: without XDG_RUNTIME_DIR there is no socket.
func SocketPath() (string, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" || !filepath.IsAbs(dir) {
		return "", errors.New("XDG_RUNTIME_DIR is not set; the API socket needs a user runtime dir (log in through systemd, or set it)")
	}
	return filepath.Join(dir, "zero", "zero-cp.sock"), nil
}

// listenSock creates the socket with the modes of ADR 0096. A socket file left
// by an earlier run is removed only when it is a socket owned by this user;
// anything else at the path is an error, never deleted.
func listenSock(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, err
	}
	if fi, err := os.Lstat(path); err == nil {
		st, ok := fi.Sys().(*syscall.Stat_t)
		if fi.Mode()&os.ModeSocket == 0 || !ok || int(st.Uid) != os.Geteuid() {
			return nil, fmt.Errorf("%s exists and is not a socket of this user; remove it by hand", path)
		}
		// a socket that answers is a live zero-cp: never remove it
		if c, err := net.Dial("unix", path); err == nil {
			c.Close()
			return nil, fmt.Errorf("%s answers: another zero-cp runs; stop it first", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	// The directory is 0700 and the peer uid is checked on every connection, so
	// the socket's mode is only a second wall: chmod sets it, with no process-wide
	// umask change (which would race other goroutines' file creation).
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// peerOK reports whether the connection comes from this user (SO_PEERCRED).
func peerOK(c net.Conn) bool {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	uid := -1
	err = raw.Control(func(fd uintptr) {
		cred, e := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if e == nil {
			uid = int(cred.Uid)
		}
	})
	return err == nil && uid == os.Geteuid()
}

// refusedOrigin: a request from a browser carries Origin; the API has no
// browser client, so any Origin is refused (no CORS).
func refusedOrigin(origin string) bool { return strings.TrimSpace(origin) != "" }
