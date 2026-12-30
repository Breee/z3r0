package zero

import (
	"strings"
	"testing"
)

// A workspace without a sandbox is shown as off, never as none.
func TestTUIStatusOnOff(t *testing.T) {
	cases := map[string]string{"running": "running", "paused": "paused", "none": "off", "unknown": "unknown"}
	for in, want := range cases {
		if got := tuiStatus(in); got != want {
			t.Errorf("tuiStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

// A finished rename clears its busy note: the note is kept under the old name
// while the work runs, and the answer names the new one (live: the status line
// kept "renaming X ..." after a rename had finished).
func TestRenameDoneClearsBusy(t *testing.T) {
	h := home{w: 100, h: 24, busy: map[string]string{"old": "renaming old ..."}}
	n, _ := h.Update(bgDone{name: "new", key: "old", what: "rename old"})
	if got := n.(home).busy; len(got) != 0 {
		t.Fatalf("busy after rename: %v, want none", got)
	}
}

// The remove question says what the remove does: the sandbox goes, the
// workspace stays and the command to delete it is named (live: the screen
// promised 'the workspace and its sandbox' but the workspace stayed).
func TestRemoveQuestionSaysWorkspaceStays(t *testing.T) {
	m := home{w: 100, h: 24}
	m.rv = &rmView{name: "dev"}
	out := strings.Join(m.removeLines(100, 20), "\n")
	if strings.Contains(out, "the workspace and its sandbox") || !strings.Contains(out, "The workspace stays") {
		t.Fatalf("remove question misstates the op:\n%s", out)
	}
}
