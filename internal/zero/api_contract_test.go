package zero

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The contract (docs/api/openapi.yaml) has no host path, and no fixed loopback
// address, except in a directory source: the Row schema's dirs field, a
// workspace's host directories (#400). Anything else that looks like a host
// path fails TestContractHasNoHostPathOutsideDirectorySources.
var hostPath = regexp.MustCompile(`(^|[\s"'(=:])(/home/|/root/|/var/|/tmp/|/etc/|/run/|/usr/|/opt/|~/|[A-Za-z]:\\|file://)`)

// directorySourcePath is the one place a host path is allowed. Any other "dirs"
// key is checked like every other field.
const directorySourcePath = "/components/schemas/Row/properties/dirs"

// contractViolations walks a decoded document and returns the paths of the
// strings that break the contract.
func contractViolations(doc any) []string {
	var out []string
	var walk func(path string, v any)
	walk = func(path string, v any) {
		if path == directorySourcePath {
			return
		}
		switch x := v.(type) {
		case map[string]any:
			for k, c := range x {
				walk(path+"/"+k, c)
			}
		case []any:
			for i, c := range x {
				walk(path+"/"+strconv.Itoa(i), c)
			}
		case string:
			if hostPath.MatchString(x) || strings.Contains(x, "127.0.0.1") || strings.Contains(x, "localhost") {
				out = append(out, path)
			}
		}
	}
	walk("", doc)
	return out
}

func TestContractHasNoHostPathOutsideDirectorySources(t *testing.T) {
	b, err := os.ReadFile("../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for _, p := range contractViolations(doc) {
		t.Errorf("%s: host path or loopback address in the contract (only directory sources may carry a host path)", p)
	}
}

// TestContractWalkerFlagsPathsOutsideTheExemption runs the real walker on a
// planted document: a host path under a dirs key elsewhere is found, the Row
// dirs field is not.
func TestContractWalkerFlagsPathsOutsideTheExemption(t *testing.T) {
	doc := map[string]any{"components": map[string]any{"schemas": map[string]any{
		"Row":    map[string]any{"properties": map[string]any{"dirs": map[string]any{"description": "/home/u/app"}}},
		"Policy": map[string]any{"properties": map[string]any{"dirs": map[string]any{"description": "/home/u/x"}}},
	}}}
	got := contractViolations(doc)
	want := []string{"/components/schemas/Policy/properties/dirs/description"}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("violations %v, want %v", got, want)
	}
}
