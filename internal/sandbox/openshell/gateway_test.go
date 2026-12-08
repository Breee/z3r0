package openshell

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeOpenshell puts an openshell on PATH that records its argv, one line per call.
func fakeOpenshell(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "argv.log")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, "openshell"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// Two providers on two gateways each name their own gateway on every call,
// and nothing relies on the process environment.
func TestProvidersNameTheirGateway(t *testing.T) {
	log := fakeOpenshell(t)
	t.Setenv("OPENSHELL_GATEWAY", "openshell")
	a, b := For("openshell-docker"), For("openshell-vm")
	if _, err := a.sh("sandbox", "list"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.sh("sandbox", "list"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("calls: %q", lines)
	}
	if !slices.Contains(strings.Fields(lines[0]), "openshell-docker") || !strings.Contains(lines[0], "--gateway") {
		t.Errorf("first call does not name its gateway: %q", lines[0])
	}
	if !slices.Contains(strings.Fields(lines[1]), "openshell-vm") {
		t.Errorf("second call does not name its gateway: %q", lines[1])
	}
	_ = exec.Command
}
