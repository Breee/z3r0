package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/gate"
)

// Owner tests (ADR 0085): ownership is recorded on the host per workspace ID.

func upd(old, ref string) gate.Update {
	n := strings.Repeat("b", 40)
	if old == "" {
		old = gate.ZeroSHA
	}
	return gate.Update{Old: old, New: n, Ref: ref}
}

func TestOwnerCreateThenUpdateOwn(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ws := "z-0123456789ab"
	claimed, err := checkBranches(ws, []gate.Update{upd("", "refs/heads/zero/fix-a")})
	if err != nil || len(claimed) != 1 {
		t.Fatalf("create: %v %v", claimed, err)
	}
	if _, err := checkBranches(ws, []gate.Update{upd(strings.Repeat("a", 40), "refs/heads/zero/fix-a")}); err != nil {
		t.Fatalf("update own: %v", err)
	}
	// the record survives the workspace: a new sandbox of the same ID continues
	if _, err := checkBranches(ws, []gate.Update{upd(strings.Repeat("a", 40), "refs/heads/zero/fix-a")}); err != nil {
		t.Fatalf("continue after new sandbox: %v", err)
	}
}

func TestOwnerRefusesForeignAndUnrecorded(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	a := "z-0123456789ab"
	b := "z-ba9876543210"
	if _, err := checkBranches(a, []gate.Update{upd("", "refs/heads/zero/shared")}); err != nil {
		t.Fatal(err)
	}
	if _, err := checkBranches(b, []gate.Update{upd(strings.Repeat("a", 40), "refs/heads/zero/shared")}); err == nil {
		t.Error("foreign update allowed")
	} else if !strings.Contains(err.Error(), "not created by this workspace") {
		t.Errorf("refusal does not name the rule: %v", err)
	}
	if _, err := checkBranches(b, []gate.Update{upd("", "refs/heads/zero/shared")}); err == nil {
		t.Error("foreign create over an owned topic allowed")
	}
	if _, err := checkBranches(a, []gate.Update{upd(strings.Repeat("a", 40), "refs/heads/zero/unrecorded")}); err == nil {
		t.Error("update of a branch with no record allowed")
	}
}

func TestOwnerReleaseOnRefusedPush(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ws := "z-0123456789ab"
	claimed, err := checkBranches(ws, []gate.Update{upd("", "refs/heads/zero/gone")})
	if err != nil {
		t.Fatal(err)
	}
	releaseAll(ws, claimed) // the forge refused the push: no claim stays
	if _, err := checkBranches("z-ba9876543210", []gate.Update{upd("", "refs/heads/zero/gone")}); err != nil {
		t.Errorf("released topic not free: %v", err)
	}
}

func TestOwnerMigratesLegacySessionBranch(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	ws := "zero-developer"
	if _, err := checkBranches(ws, []gate.Update{upd(strings.Repeat("a", 40), "refs/heads/zero/developer")}); err != nil {
		t.Errorf("legacy zero/<name> not updatable by its workspace: %v", err)
	}
	if _, err := checkBranches("z-0123456789ab", []gate.Update{upd(strings.Repeat("a", 40), "refs/heads/zero/developer")}); err == nil {
		t.Error("legacy branch updated by another workspace")
	}
}

func TestOwnerRecordPathOutsideWorkspace(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", root)
	if _, err := checkBranches("z-0123456789ab", []gate.Update{upd("", "refs/heads/zero/x")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "zero", "branch-owners.json")); err != nil {
		t.Errorf("record not in the state root: %v", err)
	}
}
