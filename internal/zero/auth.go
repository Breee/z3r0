package zero

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
)

// Auth is zero auth: the sign-in to a service the user signs in to once
// (core.Login, ADR 0105). GitLab (glab's login, ADR 0038) and LiteLLM (zero's
// PKCE sign-in, ADR 0105) go through the same code.
//
//	zero auth login  [gitlab] [--hostname H]                 sign in to GitLab
//	zero auth login  litellm --endpoint URL [--insecure-storage] [--token-file F]
//	zero auth status|logout ...                              the same forms
//
// host defaults to gitlab.com. status exits 1 when the service is not signed in.
func Auth(out io.Writer, verb, host, format string) error {
	if host == "" {
		host = gitlab.Com
	}
	if !validHost(host) {
		return fmt.Errorf("zero auth: %q is not a host name; use --hostname HOST", host)
	}
	return LoginVerb(out, verb, gitlab.Forge{HostName: host}, format)
}

// AuthGitLab is `zero auth <verb> gitlab`: the glab sign-in and the MCP sign-in
// (ADR 0110). Bare `zero auth <verb>` stays glab only (Auth).
func AuthGitLab(out io.Writer, verb, host, format string) error {
	if host == "" {
		host = gitlab.Com
	}
	if !validHost(host) {
		return fmt.Errorf("zero auth: %q is not a host name; use --hostname HOST", host)
	}
	return LoginVerb(out, verb, gitlabLogin{forge: gitlab.Forge{HostName: host}, in: os.Stdin}, format)
}

// LoginVerb runs login, logout or status for one core.Login.
func LoginVerb(out io.Writer, verb string, l core.Login, format string) error {
	switch verb {
	case "login":
		if err := l.Login(out); err != nil {
			return fmt.Errorf("zero auth login %s: %w", l.Name(), err)
		}
		fmt.Fprintf(out, "signed in to %s\n", l.Target())
		if l.Plaintext() {
			fmt.Fprintln(out, "warning: the sign-in is kept in plain text (0600); zero doctor reports it")
		}
		return nil
	case "logout":
		if err := l.Logout(); err != nil {
			return fmt.Errorf("zero auth logout %s: %w", l.Name(), err)
		}
		fmt.Fprintf(out, "signed out of %s\n", l.Target())
		return nil
	case "status":
		err := l.Status()
		if format != "" {
			s := struct {
				Service  string `json:"service" yaml:"service"`
				Host     string `json:"host" yaml:"host"`
				SignedIn bool   `json:"signed_in" yaml:"signed_in"`
				Problem  string `json:"problem,omitempty" yaml:"problem,omitempty"`
			}{Service: l.Name(), Host: l.Target(), SignedIn: err == nil}
			if err != nil {
				s.Problem = err.Error()
			}
			if ferr := Format(out, format, s); ferr != nil {
				return ferr
			}
		} else if err == nil {
			fmt.Fprintf(out, "%s: signed in\n", l.Target())
		} else {
			fmt.Fprintf(out, "%s: not signed in: %s\n", l.Target(), err)
		}
		if err != nil {
			return errNotSignedIn // exit 1, the text already says why
		}
		return nil
	}
	return fmt.Errorf("zero auth: unknown %q; use login, status or logout", verb)
}

// errNotSignedIn is the exit of status when the service is not signed in.
var errNotSignedIn = QuietExit{Code: 1}

// QuietExit ends zero with Code and prints nothing more.
type QuietExit struct{ Code int }

func (q QuietExit) Error() string { return "exit " + strconv.Itoa(q.Code) }

// validHost keeps --hostname to a plain host name, so it cannot smuggle an
// option into glab.
func validHost(h string) bool {
	return h != "" && !strings.HasPrefix(h, "-") && !strings.ContainsAny(h, " /\t\n")
}
