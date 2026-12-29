package zero

import "testing"

// TestResultLineNotPrintedTwice: the server's last progress line is the result
// text. A caller that printed progress must not get the same line again (the
// CLI printed "removed sandbox" twice on rm and "paused" on down). Without a
// progress line the result is printed.
func TestResultLineNotPrintedTwice(t *testing.T) {
	seen := Operation{
		Progress: []string{"unpushed: app: none", "removed sandbox z-1"},
		Result:   &Result{Text: "removed sandbox z-1"},
	}
	if got := resultLine(seen); got != "" {
		t.Errorf("result already printed as progress: got %q, want nothing", got)
	}
	bare := Operation{Result: &Result{Text: "kept"}}
	if got := resultLine(bare); got != "kept" {
		t.Errorf("result with no progress: got %q, want kept", got)
	}
	if got := resultLine(Operation{}); got != "done" {
		t.Errorf("no result: got %q, want done", got)
	}
}
