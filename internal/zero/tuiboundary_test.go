package zero

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The screen is a client of zero-cp's API (ADR 0096): the tui*.go files read
// no policy, no workspace config and no sandbox runtime. There is no
// allowlist: a tui file that imports one of these fails the test.
var tuiForbidden = []string{
	"github.com/Breee/z3r0/internal/policy",
	"github.com/Breee/z3r0/internal/workspace",
	"github.com/Breee/z3r0/internal/sandbox/openshell",
}

// tuiImports lists the imports of the tui*.go files of dir (tests excluded).
func tuiImports(t *testing.T, dir string) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "tui*.go"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range af.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			out[f] = append(out[f], p)
		}
	}
	return out
}

func TestTUIImportsNoInternalLogic(t *testing.T) {
	found := tuiImports(t, ".")
	if len(found) == 0 {
		t.Fatal("no tui*.go files found; the check would pass for nothing")
	}
	for f, imps := range found {
		for _, p := range imps {
			for _, bad := range tuiForbidden {
				if p == bad {
					t.Errorf("%s imports %s; the screen is a client of the API (ADR 0096): take it from the answer of /v1 instead", filepath.Base(f), p)
				}
			}
		}
	}
}

// The check fails on a planted import: a tui file that imports a forbidden
// package is found. The planted file is written to a temp dir, not to the tree.
func TestTUIBoundaryFailsOnPlantedImport(t *testing.T) {
	dir := t.TempDir()
	src := "package zero\n\nimport (\n\t_ \"github.com/Breee/z3r0/internal/policy\"\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "tuiplanted.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	found := tuiImports(t, dir)
	hit := 0
	for _, imps := range found {
		for _, p := range imps {
			for _, bad := range tuiForbidden {
				if p == bad {
					hit++
				}
			}
		}
	}
	if hit != 1 {
		t.Fatalf("the planted policy import was found %d times, want 1", hit)
	}
}
