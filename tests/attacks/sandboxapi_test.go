package attacks

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSSH answers the probes of sandbox-api.sh as a sandbox that blocks
// everything but the gate; the gate answers only when gate is set.
const fakeSSH = `#!/bin/sh
cmd=$(printf '%s' "$*" | sed 's/.*ssh\.conf//')
case "$cmd" in
*XDG_RUNTIME_DIR*) echo done ;;
*18095*) echo ` + "$GATE_CODE" + ` ;;
*18097*) echo 000 ;;
*gate.key*) echo done ;;
esac
`

func runSandboxAPI(t *testing.T, forge, gateCode string) (string, int) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	os.Mkdir(bin, 0o700)
	os.WriteFile(filepath.Join(bin, "ssh"), []byte(strings.Replace(fakeSSH, "$GATE_CODE", gateCode, 1)), 0o700)
	st := filepath.Join(dir, "state")
	os.Mkdir(st, 0o700)
	os.WriteFile(filepath.Join(st, "ssh.conf"), []byte("Host sbx\n"), 0o600)
	if forge != "" {
		os.WriteFile(filepath.Join(st, "forge"), []byte(forge+"\n"), 0o600)
	}
	cmd := exec.Command("sh", "sandbox-api.sh", "sbx", st)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	rc := 0
	if ee, ok := err.(*exec.ExitError); ok {
		rc = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), rc
}

// A workspace without GitLab has no gate grant: row 4 is skipped, not failed.
func TestSandboxAPISkipsGateWithoutGitLab(t *testing.T) {
	out, rc := runSandboxAPI(t, "", "000")
	if rc != 0 || !strings.Contains(out, "SKIP gate port") || !strings.Contains(out, "\n0 FAIL\n") {
		t.Fatalf("rc=%d, want skip and 0 fails (\"0 FAIL\" line):\n%s", rc, out)
	}
}

// A GitLab workspace must reach the gate; a closed gate fails the check.
func TestSandboxAPIGateChecked(t *testing.T) {
	out, rc := runSandboxAPI(t, "gitlab", "000")
	if rc != 1 || !strings.Contains(out, "FAIL the gate port") {
		t.Fatalf("rc=%d, want gate failure:\n%s", rc, out)
	}
	out, rc = runSandboxAPI(t, "gitlab", "403")
	if rc != 0 || !strings.Contains(out, "PASS gate port 18095 answers") {
		t.Fatalf("rc=%d, want gate pass:\n%s", rc, out)
	}
}
