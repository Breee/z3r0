package zero

import (
	"strings"
	"testing"
)

// #153/#297: the sandbox opencode must not load the checkout's opencode.json
// (its mcp block starts servers). The env switch is what the pinned opencode 2.2.6 reads.
func TestOpencodeCmdDisablesProjectConfig(t *testing.T) {
	for _, args := range []string{"", " run --"} {
		got := opencodeCmd(args)
		if !strings.HasPrefix(got, "OPENCODE_DISABLE_PROJECT_CONFIG=1 exec opencode") {
			t.Fatalf("opencodeCmd(%q) = %q, want project config disabled", args, got)
		}
		if !strings.HasSuffix(got, "opencode"+args) {
			t.Fatalf("opencodeCmd(%q) = %q, lost args", args, got)
		}
	}
}
