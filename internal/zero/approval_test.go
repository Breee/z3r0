package zero

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/policy"
)

func approvalSandbox(t *testing.T) *Sandbox {
	t.Helper()
	dir := t.TempDir()
	return &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "a", State: dir}
}

func pol(hosts ...string) *policy.Policy {
	p := &policy.Policy{Capabilities: []string{"git.read"}}
	p.Network.Allow = hosts
	return p
}

// TestApprovalSingleUse: a record works once; the second use is refused.
func TestApprovalSingleUse(t *testing.T) {
	s := approvalSandbox(t)
	shown, from := pol("a.example"), pol()
	a, err := s.issueApproval(shown, from, []string{"network a.example"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.useApproval(a.ID, shown, from); err != nil {
		t.Fatalf("first use: %v", err)
	}
	if err := s.useApproval(a.ID, shown, from); err == nil {
		t.Fatal("second use must be refused")
	}
}

// TestApprovalBoundToPolicy: a record for one shown policy does not approve a
// different one, nor a different base.
func TestApprovalBoundToPolicy(t *testing.T) {
	s := approvalSandbox(t)
	shown, from := pol("a.example"), pol()
	a, _ := s.issueApproval(shown, from, nil)
	if err := s.useApproval(a.ID, pol("a.example", "b.example"), from); err == nil {
		t.Fatal("a changed shown policy must be refused")
	}
	a, _ = s.issueApproval(shown, from, nil)
	if err := s.useApproval(a.ID, shown, pol("x.example")); err == nil {
		t.Fatal("a changed base policy must be refused")
	}
}

// TestApprovalExpires: an expired record is refused.
func TestApprovalExpires(t *testing.T) {
	s := approvalSandbox(t)
	shown, from := pol("a.example"), pol()
	a, _ := s.issueApproval(shown, from, nil)
	a.Expires = time.Now().Add(-time.Second)
	if err := s.write("approval."+a.ID, mustJSON(t, a), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.useApproval(a.ID, shown, from); err == nil {
		t.Fatal("expired record must be refused")
	}
}

// TestApprovalOtherSandbox: a record of another sandbox is refused.
func TestApprovalOtherSandbox(t *testing.T) {
	s := approvalSandbox(t)
	shown, from := pol("a.example"), pol()
	a, _ := s.issueApproval(shown, from, nil)
	a.Sandbox = "z-bbbbbbbbbbbb"
	if err := s.write("approval."+a.ID, mustJSON(t, a), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.useApproval(a.ID, shown, from); err == nil {
		t.Fatal("a record of another sandbox must be refused")
	}
}

// TestApprovalNoAnswerIsNo: an empty or unknown id is refused; nothing is read
// from the path given (no traversal).
func TestApprovalNoAnswerIsNo(t *testing.T) {
	s := approvalSandbox(t)
	for _, id := range []string{"", "../x", "a/b", "a\x00b"} {
		if err := s.useApproval(id, pol(), pol()); err == nil {
			t.Errorf("approval %q must be refused", id)
		}
	}
}

// TestApprovalFileMode: the record is 0600 in the state dir.
func TestApprovalFileMode(t *testing.T) {
	s := approvalSandbox(t)
	a, _ := s.issueApproval(pol(), pol(), nil)
	fi, err := os.Stat(filepath.Join(s.State, "approval."+a.ID))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("approval file: %v %v", fi, err)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
