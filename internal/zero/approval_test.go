package zero

import (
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
