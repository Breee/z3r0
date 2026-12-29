package zero

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Breee/z3r0/internal/forge/gitlab"
)

// Auth is zero auth: the sign-in to a forge host. GitLab is the forge zero
// has (ADR 0097); the sign-in itself is glab's stored login, which zero
// drives and does not copy (the token stays in glab's keyring).
//
//	zero auth login  [gitlab] [--hostname H]   sign in (glab, keyring)
//	zero auth status [gitlab] [--hostname H]   signed in? -o json|yaml for scripts
//	zero auth logout [gitlab] [--hostname H]   remove the stored sign-in
//
// host defaults to gitlab.com. status exits 1 when the host is not signed in.
func Auth(out io.Writer, verb, host, format string) error {
	if host == "" {
		host = gitlab.Com
	}
	if !validHost(host) {
		return fmt.Errorf("zero auth: %q is not a host name; use --hostname HOST", host)
	}
	g := gitlab.Forge{HostName: host}
	switch verb {
	case "login":
		if err := g.AuthLogin(); err != nil {
			return fmt.Errorf("zero auth login: %w", err)
		}
		fmt.Fprintf(out, "signed in to %s\n", host)
		return nil
	case "logout":
		if err := g.AuthLogout(); err != nil {
			return fmt.Errorf("zero auth logout: %w", err)
		}
		fmt.Fprintf(out, "signed out of %s\n", host)
		return nil
	case "status":
		s := g.AuthStatus()
		if format != "" {
			if err := Format(out, format, s); err != nil {
				return err
			}
		} else if s.SignedIn {
			fmt.Fprintf(out, "%s: signed in\n", host)
		} else {
			fmt.Fprintf(out, "%s: not signed in: %s\nsign in: zero auth login --hostname %s\n", host, s.Problem, host)
		}
		if !s.SignedIn {
			return errNotSignedIn // exit 1, the text already says why
		}
		return nil
	}
	return fmt.Errorf("zero auth: unknown %q; use login, status or logout", verb)
}

// errNotSignedIn is the exit of status when the host is not signed in. It is
// quiet: the status text already says why, so nothing more is printed.
var errNotSignedIn = QuietExit{Code: 1}

// QuietExit ends zero with Code and prints nothing more.
type QuietExit struct{ Code int }

func (q QuietExit) Error() string { return "exit " + strconv.Itoa(q.Code) }

// validHost keeps --hostname to a plain host name, so it cannot smuggle an
// option into glab.
func validHost(h string) bool {
	return h != "" && !strings.HasPrefix(h, "-") && !strings.ContainsAny(h, " /\t\n")
}
