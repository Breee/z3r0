package openshell

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// phaseCLI is a fake openshell: create succeeds at once (as --detach does)
// and sandbox get reports the phase in $DIR/phase, which the test sets.
const phaseCLI = `#!/bin/sh
D="$STUB_DIR"
[ "$1" = --gateway ] && shift 2
case "$1 $2" in
"sandbox create") exit 0 ;;
"sandbox get") echo "Phase: $(cat "$D/phase")" ;;
esac
exit 0
`

func phaseStub(t *testing.T, phase string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	bin := filepath.Join(dir, "openshell")
	if err := os.WriteFile(bin, []byte(phaseCLI), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "phase"), []byte(phase), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("STUB_DIR", dir)
	old, oldTimeout, oldPoll := Bin, ReadyTimeout, readyPoll
	Bin = bin
	ReadyTimeout = 200 * time.Millisecond
	readyPoll = time.Millisecond
	t.Cleanup(func() { Bin, ReadyTimeout, readyPoll = old, oldTimeout, oldPoll })
	return dir
}

// Create returns only once the sandbox is Ready: create --detach returns
// while it is still Provisioning, and an upload then fails (#402).
func TestCreateWaitsForReady(t *testing.T) {
	dir := phaseStub(t, "Provisioning")
	go func() {
		time.Sleep(20 * time.Millisecond)
		os.WriteFile(filepath.Join(dir, "phase"), []byte("Ready"), 0o644)
	}()
	var lines []string
	p := Provider{Phase: func(s string) { lines = append(lines, s) }}
	if err := p.Create("box", "img", "policy.yaml", nil, nil, "", ""); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got := strings.Join(lines, "|"); !strings.Contains(got, "sandbox Ready") {
		t.Errorf("progress lacks Ready: %q", got)
	}
}

// A sandbox that stays Provisioning fails after ReadyTimeout with its phase.
func TestCreateTimesOutWhileProvisioning(t *testing.T) {
	phaseStub(t, "Provisioning")
	err := Provider{}.Create("box", "img", "policy.yaml", nil, nil, "", "")
	if err == nil || !strings.Contains(err.Error(), `phase "Provisioning"`) || !strings.Contains(err.Error(), "not ready") {
		t.Fatalf("Create err = %v, want a not-ready error naming Provisioning", err)
	}
}

// An Error phase fails at once, without waiting out the timeout.
func TestCreateFailsFastOnError(t *testing.T) {
	phaseStub(t, "Error")
	ReadyTimeout = time.Hour
	start := time.Now()
	err := Provider{}.Create("box", "img", "policy.yaml", nil, nil, "", "")
	if err == nil || !strings.Contains(err.Error(), "failed to provision") {
		t.Fatalf("Create err = %v, want a provisioning failure", err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Error phase took %v; it must fail at once", d)
	}
}
