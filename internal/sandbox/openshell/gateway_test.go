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
// even when run concurrently from multiple goroutines, and nothing relies
// on the process environment.
func TestProvidersNameTheirGateway(t *testing.T) {
	log := fakeOpenshell(t)
	t.Setenv("OPENSHELL_GATEWAY", "openshell")
	a, b := For("openshell-docker"), For("openshell-vm")

	const n = 20
	errc := make(chan error, n*2)
	for i := 0; i < n; i++ {
		go func() {
			_, err := a.sh("sandbox", "list")
			errc <- err
		}()
		go func() {
			_, err := b.sh("sandbox", "list")
			errc <- err
		}()
	}
	for i := 0; i < n*2; i++ {
		if err := <-errc; err != nil {
			t.Fatal(err)
		}
	}

	raw, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != n*2 {
		t.Fatalf("calls count: %d, want %d", len(lines), n*2)
	}
	for _, l := range lines {
		f := strings.Fields(l)
		if !slices.Contains(f, "--gateway") {
			t.Errorf("call missing --gateway: %q", l)
		}
		hasDocker := slices.Contains(f, "openshell-docker")
		hasVM := slices.Contains(f, "openshell-vm")
		if !(hasDocker != hasVM) { // exactly one
			t.Errorf("call has unexpected gateway args: %q", l)
		}
	}
	_ = exec.Command
}
