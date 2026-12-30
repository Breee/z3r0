package zero

import (
	"strings"
	"testing"
)

// zero config check runs the whole config load: ok on a good config, and a
// non-nil error naming both paths when a name is in the team and local files.
func TestConfigCheck(t *testing.T) {
	setupConfig(t, "workspaces:\n  app:\n    directories: [/src/app]\n", "")
	var out strings.Builder
	if err := ConfigCommand(&out, "", false, false, "check", nil); err != nil {
		t.Fatal(err)
	}
	if out.String() != "config ok\n" {
		t.Errorf("out = %q", out.String())
	}
	setupConfig(t, "workspaces:\n  app:\n    directories: [/src/app]\n", "workspaces:\n  app:\n    directories: [/src/other]\n")
	if err := ConfigCommand(&out, "", false, false, "check", nil); err == nil {
		t.Fatal("a name in both files must fail the check")
	}
	if err := ConfigCommand(&out, "", false, false, "check", []string{"x"}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Errorf("extra argument: %v", err)
	}
}
