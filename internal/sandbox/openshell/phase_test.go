package openshell

import "testing"

func TestPhaseOf(t *testing.T) {
	cases := map[string]string{
		"Name: a\n  Phase: Ready\n": "Ready",
		"  Phase: Stopped\n":        "Stopped",
		"  Phase: Suspended\n":      "Suspended",
		"no phase here\n":           "",
		"":                          "",
	}
	for in, want := range cases {
		if got := phaseOf(in); got != want {
			t.Errorf("phaseOf(%q) = %q, want %q", in, got, want)
		}
	}
}
