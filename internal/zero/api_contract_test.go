package zero

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// The contract (docs/api/openapi.yaml) has no host path, and no 127.0.0.1
// assumption, except where it describes a directory source: the workspace
// "dirs" field. Anything else that looks like a path fails this test (#400).
var hostPath = regexp.MustCompile(`(^|[\s"'(=:])(/home/|/root/|/var/|/tmp/|/etc/|/run/|/usr/|/opt/|~/|[A-Za-z]:\\|file://)`)

// directorySourceFields are the only fields allowed to carry a host path.
var directorySourceFields = map[string]bool{"dirs": true}

func TestContractHasNoHostPathOutsideDirectorySources(t *testing.T) {
	b, err := os.ReadFile("../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := yaml.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if directorySourceFields[k] {
					continue
				}
				walk(path+"/"+k, child)
			}
		case []any:
			for i, child := range x {
				walk(path+"/"+strconv.Itoa(i), child)
			}
		case string:
			if hostPath.MatchString(x) {
				t.Errorf("%s: host path in the contract: %q (only directory sources may carry one)", path, x)
			}
			if strings.Contains(x, "127.0.0.1") || strings.Contains(x, "localhost") {
				t.Errorf("%s: fixed loopback address in the contract: %q", path, x)
			}
		}
	}
	walk("", doc)
}
