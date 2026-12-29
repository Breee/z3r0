package main

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The CLI is a client of zero-cp's API (ADR 0096): its workspace actions go
// through the socket. This test fails when the CLI imports internal logic it
// should not reach. The allowed imports are listed here with the reason; a new
// one needs a line here and a reason.
var cliAllowed = map[string]string{
	"internal/core":              "shared helpers and types",
	"internal/zero":              "the client (Action, the TUI) and the commands that are not on the API yet",
	"internal/install":           "host install (sudo steps); not a workspace action",
	"internal/uninstall":         "host uninstall; not a workspace action",
	"internal/setup":             "finds the openshell binary at start",
	"internal/sandbox/openshell": "sets the openshell binary path at start (openshell.Bin); no sandbox calls from the CLI",
	"internal/workspace":         "shell completion reads the config names only; no action",
	"internal/completion":        "writes the shell completion scripts at install and removes them at uninstall (ADR 0097); no workspace action",
}

func TestCLIImportsOnlyClientPackages(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", "{{join .Imports \"\\n\"}}", ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, imp := range strings.Fields(string(out)) {
		rel, ok := strings.CutPrefix(imp, "github.com/Breee/z3r0/")
		if !ok {
			continue
		}
		if _, ok := cliAllowed[rel]; !ok {
			t.Errorf("cmd/zero imports %s, which is not a client package (ADR 0096); route it through the API or add it to cliAllowed with a reason", rel)
		}
	}
	// and the list has no stale entries
	var imps []string
	for _, imp := range strings.Fields(string(out)) {
		if rel, ok := strings.CutPrefix(imp, "github.com/Breee/z3r0/"); ok {
			imps = append(imps, rel)
		}
	}
	for rel := range cliAllowed {
		if !slices.Contains(imps, rel) {
			t.Errorf("cliAllowed lists %s, which the CLI no longer imports; remove it", rel)
		}
	}
}
