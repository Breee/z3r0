package gitlab

import (
	"errors"
	"strings"
	"testing"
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

// TestAuthLoginUsesKeyring: login goes through glab with the keyring, so the
// token is not written in plain text (the doctor's advice).
func TestAuthLoginUsesKeyring(t *testing.T) {
	calls := fakeAuthGlab(t, true)
	if err := (Forge{HostName: "gitlab.example.test"}).AuthLogin(); err != nil {
		t.Fatal(err)
	}
	got := strings.Join((*calls)[0], " ")
	for _, want := range []string{"auth login", "--hostname gitlab.example.test", "--use-keyring"} {
		if !strings.Contains(got, want) {
			t.Errorf("login call %q lacks %q", got, want)
		}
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
