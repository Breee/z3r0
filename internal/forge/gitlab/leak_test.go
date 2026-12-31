package gitlab

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const leakSecret = "glpat-SECRET-do-not-leak"

// secretGlab puts a glab on PATH that prints the secret on stderr and on
// stdout, then exits 1 with the given HTTP status line (may be empty).
func secretGlab(t *testing.T, status string) {
	t.Helper()
	dir := t.TempDir()
	sh := "#!/bin/sh\necho 'token " + leakSecret + " rejected " + status + "' >&2\n" +
		"echo 'x " + leakSecret + " " + status + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

func assertNoLeak(t *testing.T, what string, msgs ...string) {
	t.Helper()
	for _, m := range msgs {
		if strings.Contains(m, leakSecret) || strings.Contains(m, "SECRET") {
			t.Errorf("%s leaks glab output: %q", what, m)
		}
	}
}

func TestGlabErrorsHideOutput(t *testing.T) {
	secretGlab(t, "(HTTP 500)")
	g := Forge{HostName: "gitlab.example.com"}
	_, err := g.projectID("group/app")
	assertNoLeak(t, "projectID", errStr(err))
	_, _, err = g.whoami()
	assertNoLeak(t, "whoami", errStr(err))
	_, err = g.Tokens()
	assertNoLeak(t, "Tokens", errStr(err))
	err = g.Revoke("12", "zero-x")
	assertNoLeak(t, "Revoke", errStr(err))
	_, err = g.Guardrails("group/app")
	assertNoLeak(t, "Guardrails", errStr(err))
	_, err = g.Mint("label", []string{"group/app"}, []string{"read_api"})
	assertNoLeak(t, "Mint", errStr(err))
	if err == nil || !strings.Contains(err.Error(), "HTTP 500") {
		t.Errorf("mint error lost the HTTP status: %v", err)
	}
}

func TestMintFailureNamesFix(t *testing.T) {
	secretGlab(t, "(HTTP 401)")
	g := Forge{HostName: "gitlab.example.com"}
	err := g.LoggedIn()
	assertNoLeak(t, "LoggedIn", errStr(err))
	if err == nil {
		t.Fatal("want an error")
	}
	_, err = g.Mint("label", nil, nil)
	assertNoLeak(t, "Mint (no project)", errStr(err))
}

func TestLoginProblemHidesToken(t *testing.T) {
	secretGlab(t, "")
	t.Setenv("GITLAB_TOKEN", leakSecret)
	g := Forge{HostName: "gitlab.example.com"}
	why := g.LoginProblem()
	assertNoLeak(t, "LoginProblem", why)
	assertNoLeak(t, "LoggedIn", errStr(g.LoggedIn()))
	s := g.AuthStatus()
	assertNoLeak(t, "AuthStatus", s.Problem)
	assertNoLeak(t, "Status", errStr(g.Status()))
}

// A token glab echoes that is not in the environment is still redacted by shape.
func TestLoginReasonRedactsTokenShape(t *testing.T) {
	out := "  x token glpat-ABCDEFGH12345678 was refused\n"
	got := LoginReason(out, func(string) string { return "" })
	assertNoLeak(t, "LoginReason", got)
	if strings.Contains(got, "ABCDEFGH") {
		t.Fatalf("token shape not redacted: %q", got)
	}
}

func errStr(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Item 3 (#552): a token in a form no pattern knows must not reach the
// reason through glab's "x" line; the line keeps only the HTTP status.
func TestLoginReasonDropsTokenLineOfUnknownShape(t *testing.T) {
	const odd = "zzz-OPAQUE-SECRET-value"
	out := "  x token " + odd + " was rejected (HTTP 401)\n"
	got := LoginReason(out, func(string) string { return "" })
	assertNoLeak(t, "LoginReason", got)
	if strings.Contains(got, odd) {
		t.Fatalf("unknown-shape token passed through: %q", got)
	}
	if !strings.Contains(got, "HTTP 401") {
		t.Errorf("HTTP status dropped: %q", got)
	}
}

// A token line without an HTTP status keeps no text of the line at all.
func TestLoginReasonTokenLineWithoutStatusKeepsNoText(t *testing.T) {
	const odd = "opaque-secret-without-shape"
	out := "  x the token " + odd + " is not accepted\n"
	got := LoginReason(out, func(string) string { return "" })
	if strings.Contains(got, odd) {
		t.Fatalf("token text passed through: %q", got)
	}
}

// A reason that wraps onto a continuation line keeps only the HTTP status,
// even when no line names a token: the continuation may carry one in any form.
func TestLoginReasonContinuationLineKeepsOnlyStatus(t *testing.T) {
	const odd = "opaque-odd-secret-value-xyz"
	out := "x authentication failed (HTTP 401)\n  " + odd + "\n"
	got := LoginReason(out, func(string) string { return "" })
	if strings.Contains(got, odd) {
		t.Fatalf("continuation text passed through: %q", got)
	}
	if got != "HTTP 401" {
		t.Errorf("got %q, want the HTTP status only", got)
	}
}

// Without an HTTP status a continuation reason becomes the generic reason.
func TestLoginReasonContinuationWithoutStatusIsGeneric(t *testing.T) {
	const odd = "opaque-odd-secret-value-xyz"
	out := "x request refused\n  " + odd + "\n"
	got := LoginReason(out, func(string) string { return "" })
	if strings.Contains(got, odd) || got != "authentication refused" {
		t.Fatalf("got %q, want the generic reason", got)
	}
}
