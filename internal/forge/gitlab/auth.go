package gitlab

import (
	"os"
	"os/exec"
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

// AuthLogin signs in to this host with glab's interactive login. The token
// goes to the OS keyring, not the plain-text glab config (zero doctor).
func (g Forge) AuthLogin() error {
	_, err := glabRun("auth", "login", "--hostname", g.HostName, "--use-keyring")
	return err
}

// AuthLogout removes the stored sign-in of this host.
func (g Forge) AuthLogout() error {
	_, err := glabRun("auth", "logout", "--hostname", g.HostName)
	return err
}

var osGetenv = os.Getenv
