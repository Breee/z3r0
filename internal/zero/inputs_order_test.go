package zero

import (
	"errors"
	"io"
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

// The input question runs before syncInputs in up(), for a new sandbox: the
// order is recorded through inputsHook, so a move of approveInputs after the
// copy makes this fail (review of 4e47e11).
func TestUpAsksInputsBeforeCopying(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir(), Directories: []string{"/srv/other-project"}}
	var order []string
	inputsHook = func() { order = append(order, "copy") }
	defer func() { inputsHook = nil }()
	orig := approveInputsHook
	approveInputsHook = func() { order = append(order, "question") }
	defer func() { approveInputsHook = orig }()
	_, upErr := s.up(io.Discard)
	// up stops at the question: nothing is copied before the yes.
	if len(order) != 1 || order[0] != "question" {
		t.Fatalf("the copy ran before the input question was answered: %v (up: %v)", order, upErr)
	}
	if !IsQuestion(upErr) {
		t.Fatalf("up did not stop at a question: %v", upErr)
	}
}

// An input-free new sandbox whose caps are already approved is not asked about
// the caps again: the input question covers the inputs only (review of 4e47e11).
func TestInputQuestionDoesNotReaskCaps(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir(), Caps: []string{"git.push"}}
	base := policy.Policy{Capabilities: []string{"git.push"}}
	if err := s.saveApproved(&base); err != nil {
		t.Fatal(err)
	}
	err := s.approveInputs()
	if err != nil {
		t.Fatalf("an approved input-free sandbox was asked again: %v", err)
	}
}

// First run approves the caps and writes them to the workspace config; the
// approved policy is not written there. A later input question on that
// sandbox must not ask about the same caps again (double question, review of
// 4e47e11).
func TestFirstRunCapsAreNotAskedAgain(t *testing.T) {
	isolateHome(t)
	proj := t.TempDir()
	setupConfig(t, "workspaces:\n  app:\n    directories: [\""+proj+"\"]\n", "")
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", Workspace: "app", State: t.TempDir(), Caps: []string{"git.push", "ssh"}}
	pol, err := s.loadPolicy()
	if err != nil {
		t.Fatal(err)
	}
	// the first-run yes is writeFirstRun: it records this policy as approved
	if err := s.writeFirstRun(pol); err != nil {
		t.Fatalf("the first-run yes did not record the policy: %v", err)
	}
	if _, err := s.approvePolicy(pol); err != nil {
		t.Fatalf("the first-run caps are asked again on the same sandbox: %v", err)
	}
}
