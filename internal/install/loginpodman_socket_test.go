package install

import (
	"errors"
	"strings"
	"testing"
)

// zero install fails when the login user's podman.socket does not start, and
// names the fix; a started socket is no error.
func TestEnableSocketFailureFailsInstall(t *testing.T) {
	var got []string
	failing := func(_ string, argv ...string) (string, error) {
		got = argv
		return "", errors.New("Failed to connect to bus")
	}
	err := enableSocket("alice", failing)
	if err == nil {
		t.Fatal("a socket that does not start must fail the install")
	}
	if strings.Join(got, " ") != "systemctl --user enable --now podman.socket" {
		t.Errorf("unexpected command: %v", got)
	}
	if !strings.Contains(err.Error(), "log in as alice") || !strings.Contains(err.Error(), "systemctl --user enable --now podman.socket") {
		t.Errorf("failure must name the fix: %v", err)
	}
	ok := func(string, ...string) (string, error) { return "", nil }
	if err := enableSocket("alice", ok); err != nil {
		t.Errorf("started socket: %v", err)
	}
}
