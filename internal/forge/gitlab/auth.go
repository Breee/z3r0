package gitlab

import (
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/Breee/z3r0/internal/core"
)

// glabRun runs glab with the arguments and returns its output. A variable so
// the tests can answer glab without running it.
var glabRun = func(args ...string) (string, error) {
	out, err := exec.Command("glab", args...).CombinedOutput()
	return string(out), err
}

// AuthState is the sign-in of one GitLab host, as zero auth status shows it.
type AuthState struct {
	Host     string `json:"host" yaml:"host"`
	SignedIn bool   `json:"signed_in" yaml:"signed_in"`
	Problem  string `json:"problem,omitempty" yaml:"problem,omitempty"`
}

// AuthStatus asks glab whether this host is signed in. A failed check is a
// state, not an error: the problem is glab's reason (LoginReason).
func (g Forge) AuthStatus() AuthState {
	s := AuthState{Host: g.HostName}
	out, err := glabRun("auth", "status", "--hostname", g.HostName)
	if err == nil {
		s.SignedIn = true
		return s
	}
	s.Problem = LoginReason(out, osGetenv)
	return s
}

// AuthLogin signs in to this host with glab's interactive login. glab gets
// the terminal (stdin, stdout, stderr), since it asks questions and shows the
// code to enter in the browser. The token goes to the OS keyring, not the
// plain-text glab config (zero doctor).
func (g Forge) AuthLogin() error {
	return glabTerminal("auth", "login", "--hostname", g.HostName)
}

// glabTerminal runs glab attached to the caller's terminal.
var glabTerminal = func(args ...string) error {
	cmd := exec.Command("glab", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// AuthLogout removes the stored sign-in of this host.
func (g Forge) AuthLogout() error {
	_, err := glabRun("auth", "logout", "--hostname", g.HostName)
	return err
}

var osGetenv = os.Getenv

// Status, Login, Logout and Plaintext make the GitLab forge a core.Login
// (ADR 0038: glab is the login; zero stores nothing of its own).
func (g Forge) Target() string { return g.HostName }

func (g Forge) Status() error {
	s := g.AuthStatus()
	if s.SignedIn {
		return nil
	}
	return fmt.Errorf("%s; sign in: zero auth login --hostname %s", s.Problem, g.HostName)
}

func (g Forge) Login(io.Writer) error { return g.AuthLogin() }

func (g Forge) Logout() error { return g.AuthLogout() }

func (g Forge) Plaintext() bool { return g.PlaintextLogin() }

var _ core.Login = Forge{}
