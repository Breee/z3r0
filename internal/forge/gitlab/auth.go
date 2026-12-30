package gitlab

import (
	"fmt"
	"os"
	"os/exec"

	"github.com/Breee/z3r0/internal/keyring"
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
// code to enter in the browser. glab's own token goes to the OS keyring, not
// the plain-text glab config (zero doctor).
//
// It then mints the host's MR-status read token (ADR 0103) and stores it in
// the OS keyring under zero's own service name, never in a sandbox. That
// token cannot push: its permissions are StatusPermissions only.
func (g Forge) AuthLogin() error {
	if err := glabTerminal("auth", "login", "--hostname", g.HostName); err != nil {
		return err
	}
	tok, err := g.MintStatusToken()
	if err != nil {
		return fmt.Errorf("signed in, but could not mint the MR-status read token: %w", err)
	}
	if err := keyring.SetToken(g.HostName, tok.Secret); err != nil {
		g.RevokeStatusToken(tok.ID) // best effort: do not leave an unrecorded token on the forge
		return fmt.Errorf("signed in, but could not store the MR-status read token in the OS keyring: %w", err)
	}
	return nil
}

// glabTerminal runs glab attached to the caller's terminal.
var glabTerminal = func(args ...string) error {
	cmd := exec.Command("glab", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// AuthLogout removes the stored sign-in of this host, and revokes and
// removes this host's MR-status read token (ADR 0103): the forge side first,
// then the keyring, so a failed revoke never loses the record of the id.
func (g Forge) AuthLogout() error {
	if tok, err := keyring.Token(g.HostName); err == nil && tok != "" {
		id, lookupErr := g.statusTokenID()
		if lookupErr == nil && id != "" {
			if err := g.RevokeStatusToken(id); err != nil {
				return fmt.Errorf("sign out: could not revoke the MR-status read token: %w", err)
			}
		}
		if err := keyring.DeleteToken(g.HostName); err != nil {
			return fmt.Errorf("sign out: could not remove the MR-status read token from the keyring: %w", err)
		}
	}
	_, err := glabRun("auth", "logout", "--hostname", g.HostName)
	return err
}

// statusTokenID finds the id of this host's MR-status token among the
// signed-in user's own active tokens, by its fixed name (ADR 0075). "" when
// none is found: nothing to revoke on the forge.
func (g Forge) statusTokenID() (string, error) {
	toks, err := g.Tokens()
	if err != nil {
		return "", err
	}
	for _, t := range toks {
		if t.Name == statusLabel {
			return t.ID, nil
		}
	}
	return "", nil
}

var osGetenv = os.Getenv
