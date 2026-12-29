package gitlab

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

// fakeGlab records the glab calls and answers the status check.
func fakeAuthGlab(t *testing.T, statusOK bool) *[][]string {
	t.Helper()
	var calls [][]string
	prev := glabRun
	t.Cleanup(func() { glabRun = prev })
	glabRun = func(args ...string) (string, error) {
		calls = append(calls, args)
		if args[1] == "status" && !statusOK {
			return "x not logged in to gitlab.example.test", errFake
		}
		return "", nil
	}
	return &calls
}

var errFake = errors.New("exit 1")

// TestAuthStatusReportsSignIn: status reads glab's check for the host.
func TestAuthStatusReportsSignIn(t *testing.T) {
	fakeAuthGlab(t, true)
	s := (Forge{HostName: "gitlab.example.test"}).AuthStatus()
	if !s.SignedIn || s.Host != "gitlab.example.test" || s.Problem != "" {
		t.Errorf("signed in: %+v", s)
	}
}

// TestAuthStatusNotSignedIn: a failed check is a status, not an error; the
// reason is glab's own line.
func TestAuthStatusNotSignedIn(t *testing.T) {
	fakeAuthGlab(t, false)
	s := (Forge{HostName: "gitlab.example.test"}).AuthStatus()
	if s.SignedIn || !strings.Contains(s.Problem, "not logged in") {
		t.Errorf("not signed in: %+v", s)
	}
}

// TestAuthLoginGivesGlabTheTerminal: login runs glab attached to the caller's
// stdin, stdout and stderr (a glab login with no terminal refuses to run).
func TestAuthLoginGivesGlabTheTerminal(t *testing.T) {
	var got []string
	prev := glabTerminal
	t.Cleanup(func() { glabTerminal = prev })
	glabTerminal = func(args ...string) error {
		got = args
		return nil
	}
	if err := (Forge{HostName: "gitlab.example.test"}).AuthLogin(); err != nil {
		t.Fatal(err)
	}
	if line := strings.Join(got, " "); !strings.Contains(line, "auth login --hostname gitlab.example.test") {
		t.Errorf("login call %q", line)
	}
}

// TestAuthLoginRealGlabOnPty runs the real glab in a pty and checks that it
// asks its own question: the terminal reached glab. No sign-in is completed,
// so no token is stored and no GitLab is contacted. Skipped without glab.
func TestAuthLoginRealGlabOnPty(t *testing.T) {
	if _, err := exec.LookPath("glab"); err != nil {
		t.Skip("glab not installed")
	}
	if runtime.GOOS == "windows" {
		t.Skip("no pty")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".state"))
	t.Setenv("GITLAB_TOKEN", "")
	t.Setenv("GITLAB_ACCESS_TOKEN", "")
	t.Setenv("OAUTH_TOKEN", "")

	// run the real AuthLogin with the test's stdio replaced by a pty
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("no pty: %v", err)
	}
	defer ptmx.Close()
	defer tty.Close()
	prevIn, prevOut, prevErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = tty, tty, tty
	t.Cleanup(func() { os.Stdin, os.Stdout, os.Stderr = prevIn, prevOut, prevErr })

	done := make(chan error, 1)
	go func() { done <- (Forge{HostName: "gitlab.example.test"}).AuthLogin() }()

	var buf bytes.Buffer
	deadline := time.After(20 * time.Second)
	read := make(chan []byte)
	go func() {
		b := make([]byte, 4096)
		for {
			n, err := ptmx.Read(b)
			if n > 0 {
				read <- append([]byte(nil), b[:n]...)
			}
			if err != nil {
				close(read)
				return
			}
		}
	}()
	for !strings.Contains(buf.String(), "API hostname") {
		select {
		case chunk, ok := <-read:
			if !ok {
				t.Fatalf("glab ended before its question; output:\n%s", buf.String())
			}
			buf.Write(chunk)
		case <-deadline:
			t.Fatalf("glab asked nothing on the terminal; output:\n%s", buf.String())
		}
	}
	// the question reached the caller's terminal: stop glab, do not sign in
	ptmx.Write([]byte{3}) // ^C
	select {
	case <-done:
	case <-time.After(10 * time.Second):
	}
}

// TestAuthLogoutCallsGlab: logout removes the stored login for the host.
func TestAuthLogoutCallsGlab(t *testing.T) {
	calls := fakeAuthGlab(t, true)
	if err := (Forge{HostName: "gitlab.example.test"}).AuthLogout(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join((*calls)[0], " "); !strings.Contains(got, "auth logout --hostname gitlab.example.test") {
		t.Errorf("logout call %q", got)
	}
}

// glab wraps its failure line; the whole sentence is the reason, not its first line.
func TestLoginReasonJoinsWrappedLine(t *testing.T) {
	out := "          \n   ERROR  \n          \n  x gitlab.example.test has not been authenticated with glab; run `glab auth login --hostname gitlab.example.test` to       \n  authenticate.                                                                                                       \n\n"
	got := LoginReason(out, func(string) string { return "" })
	want := "gitlab.example.test has not been authenticated with glab; run `glab auth login --hostname gitlab.example.test` to authenticate."
	if got != want {
		t.Errorf("reason = %q\nwant      %q", got, want)
	}
}
