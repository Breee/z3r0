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
