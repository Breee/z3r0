package workspace

import (
	"os"
	"testing"
)

// TestMain keeps every test off the user's real home and config (see the zero
// package's TestMain).
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "workspace-test-home-")
	if err != nil {
		panic(err)
	}
	for k, v := range map[string]string{
		"HOME":            dir,
		"XDG_CONFIG_HOME": dir + "/config",
		"XDG_STATE_HOME":  dir + "/state",
	} {
		os.Setenv(k, v)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
