package zero

import (
	"os"
	"testing"
)

// TestMain keeps every test off the user's real home, config and state. HOME
// and the XDG roots are temp dirs for the whole package, so no test can read
// or write ~/.config/zero (a past incident: tests overwrote the owner's file).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "zero-test-home-")
	if err != nil {
		panic(err)
	}
	for k, v := range map[string]string{
		"HOME":            dir,
		"XDG_CONFIG_HOME": dir + "/config",
		"XDG_STATE_HOME":  dir + "/state",
		"XDG_RUNTIME_DIR": dir + "/run",
	} {
		os.Setenv(k, v)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
