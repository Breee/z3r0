package doctor

import (
	"strings"
	"testing"
)

func TestCrunProblem(t *testing.T) {
	cases := []struct {
		name, rt, ver string
		warn          bool
	}{
		{"old crun warns", "crun", "1.14.1", true},
		{"old crun with prefix warns", "crun", "crun version 1.14.1", true},
		{"crun 1.15 is fine", "crun", "1.15", false},
		{"crun 1.20.2 is fine", "crun", "crun version 1.20.2", false},
		{"crun 2.0 is fine", "crun", "2.0.0", false},
		{"runc is not checked", "runc", "1.1.12", false},
		{"unreadable version is no warning", "crun", "unknown", false},
	}
	for _, c := range cases {
		got := CrunProblem(c.rt, c.ver)
		if (got != "") != c.warn {
			t.Errorf("%s: warn=%v, got %q", c.name, c.warn, got)
		}
		if c.warn && (!strings.Contains(got, `runtime = "runc"`) || !strings.Contains(got, "1.15")) {
			t.Errorf("%s: the fix is not named: %q", c.name, got)
		}
	}
}
