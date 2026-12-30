package litellmext

import (
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/model/litellm"
)

// The sandbox may reach only model and MCP routes of the external LiteLLM. A
// key-management or user route in this list would let a sandbox mint keys
// (LiteLLM 1.115.0 finding, ADR 0105).
func TestSandboxRoutesExcludeManagement(t *testing.T) {
	for _, r := range litellm.Routes {
		for _, bad := range []string{"/key", "/user", "/team", "/credentials", "/invitation", "/onboarding"} {
			if strings.HasPrefix(r.Path, bad) {
				t.Fatalf("sandbox route %s %s is a management route", r.Method, r.Path)
			}
		}
	}
}

// Finding 1 (#536): the egress rules match literal paths. An encoded slash or
// a dot segment in a rule would let a request reach a management route under a
// model path, so no rule may carry one.
func TestSandboxRoutesHaveNoEncodedSlashOrDotSegment(t *testing.T) {
	for _, r := range litellm.Routes {
		for _, bad := range []string{"%2f", "%2F", "%5c", "%5C", "..", "//"} {
			if strings.Contains(strings.ToLower(r.Path), strings.ToLower(bad)) {
				t.Errorf("route %s %s carries %q", r.Method, r.Path, bad)
			}
		}
	}
}
