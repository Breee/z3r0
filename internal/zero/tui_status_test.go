package zero

import "testing"

// A workspace without a sandbox is shown as off, never as none.
func TestTUIStatusOnOff(t *testing.T) {
	cases := map[string]string{"running": "running", "paused": "paused", "none": "off", "unknown": "unknown"}
	for in, want := range cases {
		if got := tuiStatus(in); got != want {
			t.Errorf("tuiStatus(%q) = %q, want %q", in, got, want)
		}
	}
}
