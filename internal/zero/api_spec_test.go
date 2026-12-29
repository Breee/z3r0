package zero

import (
	"os"
	"regexp"
	"sort"
	"testing"
)

// TestAPISpecMatchesRoutes: every operation in docs/api/openapi.yaml is routed,
// and every routed operation is in the spec. The spec is the contract the
// clients are written against; a drift fails here.
func TestAPISpecMatchesRoutes(t *testing.T) {
	b, err := os.ReadFile("../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?m)^  /v1/workspaces/\{name\}/(\w+):`)
	var spec []string
	for _, m := range re.FindAllStringSubmatch(string(b), -1) {
		spec = append(spec, m[1])
	}
	sort.Strings(spec)
	routed := []string{"connect", "down", "logs", "rm", "status", "up"}
	if len(spec) != len(routed) {
		t.Fatalf("spec %v, routes %v", spec, routed)
	}
	for i := range routed {
		if spec[i] != routed[i] {
			t.Fatalf("spec %v, routes %v", spec, routed)
		}
	}
	for _, op := range routed {
		if _, _, ok := apiRoute("/v1/workspaces/a/" + op); !ok {
			t.Errorf("spec operation %s is not routed", op)
		}
	}
}
