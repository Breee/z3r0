package zero

import (
	"errors"
	"testing"

	"github.com/Breee/z3r0/internal/policy"
)

// For an existing sandbox, a team-added input directory is a question before
// anything is copied into the stage the sandbox mounts (review of 87736be).
func TestExistingSandboxAsksBeforeCopyingNewInput(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir(), Directories: []string{"/srv/other-project"}}
	base := policy.Policy{Capabilities: policy.DefaultCaps}
	if err := s.saveApproved(&base); err != nil {
		t.Fatal(err)
	}
	if err := s.approveInputs(); !errors.As(err, new(*needsConfirm)) {
		t.Fatalf("a new input directory on an existing sandbox was not asked before the copy: %v", err)
	}
}

// A new team instruction or skill on an approved workspace is a question too.
func TestNewInstructionOrSkillIsAQuestion(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir(), Instructions: []string{"/home/x/notes.md"}, Skills: []string{"/home/x/skill"}}
	base := policy.Policy{Capabilities: policy.DefaultCaps}
	if err := s.saveApproved(&base); err != nil {
		t.Fatal(err)
	}
	pol, err := s.loadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.approvePolicy(pol); !errors.As(err, new(*needsConfirm)) {
		t.Fatalf("a new instruction or skill passed without a question: %v", err)
	}
}

// A new sandbox with a team input directory is a question before syncInputs
// copies anything (review of a7de473): the input question does not depend on
// the sandbox existing.
func TestNewSandboxAsksBeforeCopyingInput(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir(), Directories: []string{"/srv/other-project"}}
	if err := s.approveInputs(); !errors.As(err, new(*needsConfirm)) {
		t.Fatalf("a new sandbox copied a team input without a question: %v", err)
	}
}

// Narrow check: an input question on a new sandbox does not re-ask the caps
// (the baseline is the inputs only, not DefaultCaps).
func TestInputQuestionDoesNotReaskCaps(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir()}
	if err := s.approveInputs(); err != nil && IsQuestion(err) {
		t.Fatalf("an input-free new sandbox was asked about caps: %v", err)
	}
}
