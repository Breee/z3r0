package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

func TestValidName(t *testing.T) {
	for _, ok := range []string{"developer", "argocd cluster apps", "Kunde Müller – Prod", strings.Repeat("a", MaxNameLen)} {
		if err := ValidName(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", " x", "x ", "-x", "a\nb", "a\tb", strings.Repeat("a", MaxNameLen+1)} {
		if ValidName(bad) == nil {
			t.Errorf("%q taken", bad)
		}
	}
}

func TestAssignIDs(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root := core.StateRoot()
	os.MkdirAll(filepath.Join(root, "zero-old"), 0o700)                 // made before IDs, fits
	os.MkdirAll(filepath.Join(root, "zero-argocd-cluster-apps"), 0o700) // a failed start: too long

	stale, err := Assign([]string{"old", "argocd-cluster-apps", "new one"})
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 1 || stale[0] != "zero-argocd-cluster-apps" {
		t.Errorf("stale %v", stale)
	}
	ids, _ := IDs()
	fresh := regexp.MustCompile(`^z-[0-9a-f]{12}$`)
	if ids["old"] != "zero-old" || !fresh.MatchString(ids["argocd-cluster-apps"]) || !fresh.MatchString(ids["new one"]) || ids["argocd-cluster-apps"] == ids["new one"] {
		t.Fatalf("ids %v", ids)
	}
	again, _ := Assign([]string{"old", "argocd-cluster-apps", "new one"})
	if ids2, _ := IDs(); len(again) != 0 || ids2["new one"] != ids["new one"] {
		t.Errorf("a second assign changed the IDs: %v %v", again, ids2)
	}

	// Renamed by hand: a new name while a name with state left. Never guessed.
	os.MkdirAll(filepath.Join(root, ids["new one"]), 0o700)
	_, err = Assign([]string{"old", "argocd-cluster-apps", "renamed"})
	var r *Renamed
	if !errors.As(err, &r) || r.New[0] != "renamed" || r.Gone[0] != "new one" || !strings.Contains(err.Error(), "zero ctx rename OLD NEW") {
		t.Fatalf("renamed by hand: %v", err)
	}
	if ids2, _ := IDs(); ids2["renamed"] != "" {
		t.Error("a guessed ID was given")
	}
	if err := Rename("new one", "renamed"); err != nil {
		t.Fatal(err)
	}
	if ids2, _ := IDs(); ids2["renamed"] != ids["new one"] || ids2["new one"] != "" {
		t.Errorf("rename: %v", ids2)
	}

	// A name that left without state is forgotten, not asked about.
	if _, err := Assign([]string{"old", "renamed", "third"}); err != nil {
		t.Fatalf("left without state: %v", err)
	}
	if ids2, _ := IDs(); ids2["argocd-cluster-apps"] != "" || ids2["third"] == "" {
		t.Errorf("ids %v", ids2)
	}

	// Left on purpose: kept as left until zero ctx rm.
	if err := Leave("renamed"); err != nil {
		t.Fatal(err)
	}
	left, _ := Left()
	if left[ids["new one"]] != "renamed" {
		t.Errorf("left %v", left)
	}
	if err := Forget(ids["new one"]); err != nil {
		t.Fatal(err)
	}
	if left, _ := Left(); len(left) != 0 {
		t.Errorf("forget left: %v", left)
	}
	if b, _ := os.ReadFile(idPath()); !strings.HasPrefix(string(b), "# Written by zero") {
		t.Errorf("no head comment:\n%s", b)
	}
}

func TestIDFileRefusesForeignIDs(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	os.MkdirAll(core.StateRoot(), 0o700)
	os.WriteFile(idPath(), []byte("version: 1\nworkspaces:\n  a: ../../etc\n"), 0o600)
	if _, err := IDs(); err == nil || !strings.Contains(err.Error(), "which zero does not make") {
		t.Fatalf("a path as ID: %v", err)
	}
}
