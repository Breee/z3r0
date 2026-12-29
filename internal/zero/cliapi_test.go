package zero

import (
	"strings"
	"testing"
)

// TestYesNoTerminalIsNo: without a terminal the approval question is No; an
// empty answer is No too.
func TestYesNoTerminalIsNo(t *testing.T) {
	a := &Approval{Sandbox: "z-aaaaaaaaaaaa", Widens: []string{"network a.example"}}
	var out strings.Builder
	if Yes(strings.NewReader("y\n"), &out, a) {
		t.Fatal("no terminal must be No, even with y")
	}
}

// TestCLIAPINeedsWorkspaceName: the CLI side refuses to act without a name.
func TestAPIMethods(t *testing.T) {
	for op, want := range map[string]string{"up": "POST", "down": "POST", "rm": "POST", "status": "GET", "logs": "GET", "connect": "GET"} {
		if got := apiMethod(op); got != want {
			t.Errorf("%s: %s, want %s", op, got, want)
		}
	}
}
