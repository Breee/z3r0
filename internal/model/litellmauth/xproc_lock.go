package litellmauth

import (
	"os"
	"path/filepath"
	"syscall"
)

// lockFile takes an exclusive flock on a file in dir, so that every process
// that signs in to the same endpoint (the CLI and zero-cp) serialises its
// refresh. The lock is released when the returned func runs (ADR 0105).
func lockFile(dir, endpoint string) (func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "refresh-"+safeName(endpoint)+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

func safeName(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '/' || c == ':' {
			c = '_'
		}
		b = append(b, c)
	}
	return string(b)
}

// Lock is the cross-process refresh lock of litellmauth (ADR 0105), exported
// for the MCP sign-in of the GitLab host (ADR 0110). The returned func unlocks.
func Lock(dir, key string) (func(), error) { return lockFile(dir, key) }
