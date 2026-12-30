package zero

import (
	"strings"
	"testing"
)

// #473: the server writes only the first-run policy it offered. A request that
// names a host outside the package sources, or an unknown permission, is
// refused before anything is shown or written, even with approve set (which
// skips the question).
func TestFirstRunRefusesWhatWasNotOffered(t *testing.T) {
	cases := []struct {
		name string
		sent PolicyOf
		want string
	}{
		{"host not offered", PolicyOf{Capabilities: []string{"git.read"}, Allow: []string{"evil.example.com"}}, "evil.example.com"},
		{"unknown permission", PolicyOf{Capabilities: []string{"git.read", "root.shell"}}, "root.shell"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			name, _ := startFirstRunServer(t)
			before := policyOf(t, name)
			sent := c.sent
			var shown int
			out, err := doAction("up", name, UpRequest{Policy: &sent, Approve: true}, func(op Operation) bool {
				if op.Result != nil && op.Result.Kind == "first_run" {
					shown++
				}
				return true
			}, func(string) {})
			if err == nil {
				t.Fatalf("up with %s succeeded (%s)", c.name, out)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("the refusal does not name %q: %v", c.want, err)
			}
			if shown != 0 {
				t.Fatalf("the question showed a policy that was not offered")
			}
			after := policyOf(t, name)
			if len(after.Capabilities) != len(before.Capabilities) || len(after.Network.Allow) != len(before.Network.Allow) {
				t.Fatalf("config changed by a refused policy: before %+v after %+v", before, after)
			}
		})
	}
}
