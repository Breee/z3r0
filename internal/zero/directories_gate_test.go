package zero

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/workspace"
)

// A team-sourced directory that an approved workspace did not have before is
// a question: the sandbox copies the directory in (review of 51eab5d).
func TestNewTeamDirectoryIsAQuestion(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir(), Directories: []string{"/srv/other-project"}}
	base := policy.Policy{Capabilities: policy.DefaultCaps}
	if err := s.saveApproved(&base); err != nil {
		t.Fatal(err)
	}
	next := base
	next.Directories = []string{"/srv/other-project"}
	if _, err := s.approvePolicy(&next); !errors.As(err, new(*needsConfirm)) {
		t.Fatalf("a new team directory passed without a question: %v", err)
	}
}

// A build: workspace whose approval was recorded is not asked again on the
// next up: the recorded identity and the compared identity are the same form.
func TestBuildApprovalIsStableAcrossUps(t *testing.T) {
	isolateHome(t)
	top := t.TempDir()
	if err := os.WriteFile(filepath.Join(top, "Containerfile"), []byte("FROM x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Top: top, Build: &workspace.Build{Context: "."}}
	s.Approve = true
	if err := s.recordImageApproval(); err != nil {
		t.Fatal(err)
	}
	s.Approve = false
	runCmdHook = func([]string) {}
	defer func() { runCmdHook = nil }()
	if _, err := s.baseImageIfApproved(); IsQuestion(err) {
		t.Fatalf("an approved build asks again on the next up: %v", err)
	}
}

// The build: identity is the same in policy.approved as the policy the up
// builds from: after a yes through approvePolicy, the next up with the same
// config is not a question (ask-forever check, review of 51eab5d).
func TestLoadPolicyKeepsBuildWithoutImage(t *testing.T) {
	isolateHome(t)
	top := t.TempDir()
	if err := os.WriteFile(filepath.Join(top, "Containerfile"), []byte("FROM x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Top: top, Build: &workspace.Build{Context: "."}}
	p, err := s.loadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	s.Approve = true
	if _, err := s.approvePolicy(p); err != nil {
		t.Fatalf("the yes failed: %v", err)
	}
	if err := s.saveApproved(p); err != nil {
		t.Fatal(err)
	}
	s.Approve = false
	p2, err := s.loadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.approvePolicy(p2); IsQuestion(err) {
		t.Fatalf("an approved build asks on every up: %v", err)
	}
}

// The real sequence of an approved build: the image yes is recorded
// (recordImageApproval), then the policy question runs on the next up. The
// approval must hold on that next up (review of 8474355: it asked forever).
func TestApprovedBuildDoesNotAskForever(t *testing.T) {
	isolateHome(t)
	top := t.TempDir()
	if err := os.WriteFile(filepath.Join(top, "Containerfile"), []byte("FROM x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Top: top, Build: &workspace.Build{Context: "."}}
	if err := s.recordImageApproval(); err != nil {
		t.Fatal(err)
	}
	p, err := s.loadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.approvePolicy(p); IsQuestion(err) {
		t.Fatalf("an approved build asks on every up: %v", err)
	}
}

// After an approved build, a changed Containerfile is a question again.
func TestChangedContainerfileAfterApprovalAsks(t *testing.T) {
	isolateHome(t)
	top := t.TempDir()
	file := filepath.Join(top, "Containerfile")
	if err := os.WriteFile(file, []byte("FROM x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Top: top, Build: &workspace.Build{Context: "."}}
	if err := s.recordImageApproval(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("FROM y\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := s.loadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.approvePolicy(p); !IsQuestion(err) {
		t.Fatalf("a changed Containerfile did not ask: %v", err)
	}
}
