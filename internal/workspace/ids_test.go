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
	names := []string{"argocd-cluster-apps", "new one"}

	fresh := regexp.MustCompile(`^z-[0-9a-f]{12}$`)
	nid, err := Assign("new one", names, false)
	if err != nil || !fresh.MatchString(nid) {
		t.Fatalf("new: %q %v", nid, err)
	}
	if again, _ := Assign("new one", names, false); again != nid {
		t.Errorf("a second ensure changed the ID: %q %q", again, nid)
	}
	if ids, _ := IDs(); Lookup(ids, "new one") != nid {
		t.Errorf("ids %v", ids)
	}

	// Renamed by hand: a new name while a name with state left. Never guessed.
	os.MkdirAll(filepath.Join(root, nid), 0o700)
	names = []string{"argocd-cluster-apps", "renamed"}
	_, err = Assign("renamed", names, false)
	var r *Renamed
	if !errors.As(err, &r) || r.New[0] != "renamed" || r.Gone[0] != "new one" || !strings.Contains(err.Error(), "zero -w OLD workspace rename NEW") {
		t.Fatalf("renamed by hand: %v", err)
	}
	if ids, _ := IDs(); ids["renamed"] != "" {
		t.Error("a guessed ID was given")
	}
	if g := RenamedFrom("renamed", names); len(g) != 1 || g[0] != "new one" {
		t.Errorf("RenamedFrom = %v", g)
	}
	if g := RenamedFrom("new one", names); g != nil {
		t.Errorf("RenamedFrom of a mapped name = %v", g)
	}
	// Created by zero itself: a new ID, no question.
	if cid, err := Assign("created", names, true); err != nil || !fresh.MatchString(cid) || cid == nid {
		t.Fatalf("created: %q %v", cid, err)
	}
	if err := Rename("new one", "renamed"); err != nil {
		t.Fatal(err)
	}
	if ids, _ := IDs(); ids["renamed"] != nid || ids["new one"] != "" {
		t.Errorf("rename: %v", ids)
	}
	if err := Leave(nid); err != nil {
		t.Fatal(err)
	}
	if ids, _ := IDs(); ids["renamed"] != "" {
		t.Errorf("forget: %v", ids)
	}
	if b, _ := os.ReadFile(idPath()); !strings.HasPrefix(string(b), "# Written by zero") {
		t.Errorf("no head comment:\n%s", b)
	}
}

func TestAssignAcceptanceCases(t *testing.T) {
	for _, invalid := range []string{"", " leading", "-option"} {
		if _, err := Assign(invalid, nil, true); err == nil {
			t.Errorf("Assign accepted invalid name %q", invalid)
		}
	}
	for _, tc := range []struct {
		name        string
		mapped      string
		config      []string
		created     bool
		wantRenamed bool
		wantFresh   bool
	}{
		{name: "fresh", wantFresh: true},
		{name: "hand rename", mapped: "z-0123456789ab", config: []string{"renamed by hand"}, wantRenamed: true},
		{name: "left with no state", mapped: "z-0123456789ab", wantFresh: true},
		{name: "left on purpose", mapped: "z-0123456789ab", created: true, wantFresh: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			root := core.StateRoot()
			name := "new workspace"
			if tc.mapped != "" {
				if err := withIDs(func(f *idFile) (bool, error) {
					f.Workspaces["old name"] = tc.mapped
					return true, nil
				}); err != nil {
					t.Fatal(err)
				}
				if tc.wantRenamed {
					if err := os.MkdirAll(filepath.Join(root, tc.mapped), 0o700); err != nil {
						t.Fatal(err)
					}
				}
			}

			id, err := Assign(name, tc.config, tc.created)
			var renamed *Renamed
			if tc.wantRenamed != errors.As(err, &renamed) {
				t.Fatalf("renamed error = %v", err)
			}
			if tc.wantRenamed {
				if id != "" {
					t.Fatalf("hand rename assigned %q", id)
				}
				return
			}
			if err != nil {
				t.Fatalf("Assign = %q, %v", id, err)
			}
			if tc.wantFresh && !regexp.MustCompile(`^z-[0-9a-f]{12}$`).MatchString(id) {
				t.Fatalf("fresh ID = %q", id)
			}
		})
	}
}

func TestStateDirsAndDerivedNames(t *testing.T) {
	root := t.TempDir()
	for _, base := range []string{"z-0123456789ab", "zero-old", "z-invalid", "other"} {
		if err := os.MkdirAll(filepath.Join(root, base), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if got := StateDirs(root); len(got) != 1 || filepath.Base(got[0]) != "z-0123456789ab" {
		t.Fatalf("StateDirs = %v", got)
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
