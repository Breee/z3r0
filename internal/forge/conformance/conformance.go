// Package conformance holds the checks every core.ForgeHost must pass.
package conformance

import (
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// Run checks permissions and the token lifecycle of f. The forge must be
// signed in as one user who owns the tokens it lists.
func Run(t *testing.T, f core.ForgeHost) {
	t.Helper()
	if _, err := f.Permissions([]string{"no.such.cap"}, nil); err == nil {
		t.Error("Permissions: unknown capability accepted")
	}
	perms, err := f.Permissions([]string{"git.read"}, []string{"get_project"})
	if err != nil || len(perms) == 0 {
		t.Fatalf("Permissions: %v, %v", perms, err)
	}

	const label = "conf-token"
	m, err := f.Mint(label, []string{"group/conf-project"}, perms)
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	if m.Secret == "" || m.ID == "" || m.Name != label {
		t.Fatalf("Mint: got %+v, want secret, id and name %q", m, label)
	}
	toks, err := f.Tokens()
	if err != nil {
		t.Fatalf("Tokens: %v", err)
	}
	if !has(toks, m.ID, label) {
		t.Fatalf("Tokens: minted token %s %q not listed: %+v", m.ID, label, toks)
	}
	if err := f.Revoke(m.ID, "other-name"); err == nil {
		t.Error("Revoke: token with another name accepted")
	}
	if err := f.Revoke(m.ID, label); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	toks, err = f.Tokens()
	if err != nil {
		t.Fatalf("Tokens after Revoke: %v", err)
	}
	if has(toks, m.ID, label) {
		t.Fatalf("Tokens: revoked token %s still listed", m.ID)
	}
}

func has(toks []core.Token, id, name string) bool {
	for _, t := range toks {
		if t.ID == id && t.Name == name {
			return true
		}
	}
	return false
}
