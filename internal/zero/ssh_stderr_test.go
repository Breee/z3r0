package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An ssh child that fails must say why: its stderr is the error (#402). The
// laptop's 255 "Bad owner or permissions" was reported only as an exit status.
func TestSshErrorCarriesStderr(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "ssh")
	script := "#!/bin/sh\necho 'Bad owner or permissions on /etc/ssh/ssh_config.d/20-systemd-ssh-proxy.conf' >&2\nexit 255\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := &Sandbox{Name: "z-test", Host: "openshell-z-test.default", State: t.TempDir()}
	if err := os.WriteFile(filepath.Join(s.State, "ssh.conf"), []byte("Host x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := s.ssh("true")
	if err == nil || !strings.Contains(err.Error(), "Bad owner or permissions") {
		t.Fatalf("ssh error = %v, want the ssh stderr in it", err)
	}
}
