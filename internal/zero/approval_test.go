package zero

import (
	"fmt"
	"io"
	"testing"
)

// TestNeedsConfirmationRefusesWithoutDecision: a widened policy with no decision
// stops with the lines and the hashes to confirm; a policy that does not widen
// needs nothing.
func TestNeedsConfirmationRefusesWithoutDecision(t *testing.T) {
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir()}
	if _, err := s.approvePolicy(testPolicy()); err != nil {
		t.Fatalf("a policy that does not widen asked: %v", err)
	}
	var need *needsConfirm
	if _, err := s.approvePolicy(testPolicy("evil.example")); !errorsAs(err, &need) {
		t.Fatalf("a widened policy passed without a decision: %v", err)
	}
	if len(need.Widens) == 0 || need.ShownHash == "" || need.FromHash == "" {
		t.Fatalf("the stop carries no diff or hashes: %+v", need)
	}
}

// TestDecisionIsUsedOnce: the operation's decision is taken by the run it was
// made for; cleared after the run, a second run asks again.
func TestDecisionIsUsedOnce(t *testing.T) {
	shown := testPolicy("evil.example")
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir()}
	s.decision = &decision{ShownHash: policyHash(shown), FromHash: policyHash(testPolicy())}
	if _, err := s.approvePolicy(shown); err != nil {
		t.Fatalf("the decision was refused: %v", err)
	}
	s.decision = nil
	if _, err := s.approvePolicy(shown); err == nil {
		t.Fatal("a used decision still passed")
	}
}

// TestUpClearsDecisionAfterRun: upAsk runs the decision it was given and then
// clears it, so the next up of the same sandbox asks again. Without the defer
// in upAsk the decision survives the run and a later up needs no answer.
func TestUpClearsDecisionAfterRun(t *testing.T) {
	isolateHome(t)
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir()}
	s.decision = &decision{ShownHash: "x", FromHash: "y"}
	// upAsk's checks fail first (no repos), which is the path under test: the
	// decision must not outlive the run either way
	_ = s.upAsk(UpRequest{}, func(string, []string) bool { return false }, io.Discard)
	if s.decision != nil {
		t.Fatal("the decision survived the run; the next up would not ask")
	}
}

// TestToolsAndImageNeedApproval: widening the tools or changing the image of an
// approved policy stops the operation with the lines; the yes for exactly that
// policy passes; narrowing the tools needs nothing.
func TestToolsAndImageNeedApproval(t *testing.T) {
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir()}
	base := testPolicy()
	base.Tools = []string{"list_issues"}
	if err := s.saveApproved(base); err != nil {
		t.Fatal(err)
	}
	wide := testPolicy()
	wide.Tools = []string{"list_issues", "create_merge_request"}
	var need *needsConfirm
	if _, err := s.approvePolicy(wide); !errorsAs(err, &need) {
		t.Fatalf("a new tool passed without a decision: %v", err)
	}
	if fmt.Sprint(need.Widens) != "[tool create_merge_request]" {
		t.Fatalf("widens = %v", need.Widens)
	}
	s.decision = &decision{ShownHash: policyHash(wide), FromHash: policyHash(base)}
	if _, err := s.approvePolicy(wide); err != nil {
		t.Fatalf("the yes for this policy was refused: %v", err)
	}

	img := testPolicy()
	img.Tools = []string{"list_issues"}
	img.Image = "ghcr.io/x/y:2"
	s.decision = nil
	if _, err := s.approvePolicy(img); !errorsAs(err, &need) {
		t.Fatalf("an image change passed without a decision: %v", err)
	}
	if fmt.Sprint(need.Widens) != "[image (dev image) -> ghcr.io/x/y:2]" {
		t.Fatalf("image widens = %v", need.Widens)
	}

	narrow := testPolicy()
	if _, err := s.approvePolicy(narrow); err != nil {
		t.Fatalf("narrowing the tools asked: %v", err)
	}
}
