package zero

import (
	"strings"
	"testing"
)

// #454: the gate port answers for any login user, so doctor passes zero-cp
// only when this user's own unit is active.
func TestZeroCPOwnProblem(t *testing.T) {
	if got := zeroCPOwnProblem("active"); got != "" {
		t.Fatalf("active unit: %q", got)
	}
	for _, st := range []string{"activating", "failed", "inactive", "unknown"} {
		got := zeroCPOwnProblem(st)
		if !strings.Contains(got, "18095 answers") || !strings.Contains(got, st) {
			t.Errorf("state %s: %q", st, got)
		}
	}
}
