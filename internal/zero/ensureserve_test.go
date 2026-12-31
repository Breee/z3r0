package zero

import "testing"

// Item 6 (#402): after systemctl start, zero-cp may answer a moment later; the
// client waits for it instead of failing at the first look.
func TestEnsureServeWaitsForReadiness(t *testing.T) {
	oldUp := gateUp
	t.Cleanup(func() { gateUp = oldUp })
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	calls := 0
	gateUp = func() bool {
		calls++
		return calls > 5 // answers after a few polls
	}
	if err := ensureServe(); err != nil {
		t.Fatalf("a zero-cp that answers late was refused: %v", err)
	}
	if calls <= 5 {
		t.Fatalf("ensureServe did not poll until readiness (%d calls)", calls)
	}
}
