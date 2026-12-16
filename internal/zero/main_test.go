package zero

import (
	"os"
	"testing"
)

// TestMain keeps every test off the user's real state: zero's state root
// (machine id, sandbox state) is a temp dir unless a test sets its own.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "zero-test-state-")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_STATE_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
