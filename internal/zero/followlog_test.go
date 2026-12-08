package zero

import (
	"strings"
	"testing"
)

// The follow command must end its remote tail when the session ends. The live
// check (issue #204) counts remote tails after a local SIGKILL: the plain tail
// leaves one per run, the watcher form leaves none. This test pins the shape
// that makes that happen: the tail runs in the background and a read from
// stdin ends it.
func TestFollowLogCommandShape(t *testing.T) {
	for _, want := range []string{"tail -n 200 -f", "& T=$!", "cat >/dev/null", "kill $T"} {
		if !strings.Contains(followLogCommand, want) {
			t.Errorf("follow command misses %q: %s", want, followLogCommand)
		}
	}
}
