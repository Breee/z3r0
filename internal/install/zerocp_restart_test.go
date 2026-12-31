package install

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// restartFunc is the restart_zero_cp function of install.sh, taken from the
// script itself, so the test runs the real restart and no-bus branches.
func restartFunc(t *testing.T) string {
	t.Helper()
	src, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "restart_zero_cp() {")
	if i < 0 {
		t.Fatal("install.sh has no restart_zero_cp function")
	}
	j := strings.Index(s[i:], "\n}\n")
	if j < 0 {
		t.Fatal("restart_zero_cp is not closed")
	}
	return s[i : i+j+3]
}

// fakeTools puts fake sudo, systemctl and pkill first on PATH. sudo checks that
// it is run as "-u ztest", drops that and env's variables, and runs the rest.
// It returns the log file and the directory that holds the fakes.
func fakeTools(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls.log")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// sudo -u USER env VAR=... CMD...: logs the command, then runs it
	// the user must come first: "sudo -u ztest ..." (an unnamed or wrong user is a failure)
	write("sudo", `[ "$1" = -u ] && [ "$2" = ztest ] || { echo "sudo: wrong user: $*" >>`+log+`; exit 1; }
shift 2
[ "$1" = env ] && shift && while [ "${1#*=}" != "$1" ]; do shift; done
echo "sudo $*" >>`+log+`
exec "$@"
`)
	write("systemctl", `echo "systemctl $*" >>`+log+"\n")
	write("pkill", `echo "pkill $*" >>`+log+"\n")
	return log, dir
}

// runRestart runs restart_zero_cp for user "ztest" with a fake bus when bus is
// true, and returns the calls made and the script's stderr.
func runRestart(t *testing.T, bus bool) (string, string) {
	t.Helper()
	log, fakes := fakeTools(t)
	root := t.TempDir()
	uid := "4242"
	runDir := filepath.Join(root, "run", "user", uid)
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// /run/user/UID is fixed in the script; the test substitutes the root
	// of the fake run tree with sed on the function text.
	body := strings.ReplaceAll(restartFunc(t), "/run/user/", filepath.Join(root, "run", "user")+"/")
	if bus {
		ln, err := net.Listen("unix", filepath.Join(runDir, "bus"))
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
	}
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(filepath.Join(home, ".config", "systemd", "user"), 0o700); err != nil {
		t.Fatal(err)
	}
	script := body + "\nrestart_zero_cp ztest " + uid + " " + home + "\n"
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = []string{"PATH=" + fakes + ":/usr/bin:/bin"}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("restart_zero_cp failed: %v: %s", err, stderr.String())
	}
	calls, _ := os.ReadFile(log)
	return string(calls), stderr.String()
}

// With a user bus, install restarts the login user's zero-cp through sudo, as
// that user, with the bus's runtime dir; nothing is only printed.
func TestRestartZeroCPWithBusRestartsUnit(t *testing.T) {
	calls, stderr := runRestart(t, true)
	if !strings.Contains(calls, "sudo systemctl --user restart zero-cp.service") {
		t.Fatalf("the unit was not restarted through sudo:\n%s", calls)
	}
	if !strings.Contains(calls, "sudo systemctl --user enable zero-cp.service") {
		t.Fatalf("the unit was not enabled:\n%s", calls)
	}
	if strings.Contains(stderr, "no user session bus") {
		t.Fatalf("the no-bus message printed with a bus: %s", stderr)
	}
}

// Without a bus, nothing is restarted: the script says so, names the command
// to run as the user, and says that an old zero-cp keeps running.
func TestRestartZeroCPWithoutBusOnlyTellsTheCommand(t *testing.T) {
	calls, stderr := runRestart(t, false)
	if strings.Contains(calls, "restart") || strings.Contains(calls, "enable") {
		t.Fatalf("a unit was restarted without a bus:\n%s", calls)
	}
	for _, want := range []string{"no user session bus for ztest", "was not restarted", "systemctl --user restart zero-cp", "keeps running"} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("the no-bus message lacks %q: %s", want, stderr)
		}
	}
}
