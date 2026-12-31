package zero

import (
	"strings"
	"testing"
)

// stubServe replaces the seams of ensureServe and restores them at cleanup.
// up: gate answers; calls counts gate polls.
type serveStub struct {
	up, unit, restarted, started bool
	version                      string
}

func stubServe(t *testing.T, s *serveStub) {
	t.Helper()
	oldUp, oldVer, oldUnit, oldRestart := gateUp, serveVersion, serveUnitInstalled, restartServe
	oldStart := startServe
	t.Cleanup(func() {
		gateUp, serveVersion, serveUnitInstalled, restartServe = oldUp, oldVer, oldUnit, oldRestart
		startServe = oldStart
	})
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	gateUp = func() bool { return s.up }
	serveVersion = func() (string, error) { return s.version, nil }
	serveUnitInstalled = func() bool { return s.unit }
	restartServe = func() error { s.restarted = true; s.up = true; s.version = Version(); return nil }
	startServe = func() error { s.started = true; s.up = true; s.version = Version(); return nil }
}

// Item 6 (#402): after systemctl start, zero-cp may answer a moment later; the
// client waits for it instead of failing at the first look.
func TestEnsureServeWaitsForReadiness(t *testing.T) {
	calls := 0
	s := &serveStub{version: Version(), unit: true}
	stubServe(t, s)
	gateUp = func() bool { calls++; return calls > 5 }
	startServe = func() error { return nil }
	if err := ensureServe(); err != nil {
		t.Fatalf("a zero-cp that answers late was refused: %v", err)
	}
	if calls <= 5 {
		t.Fatalf("ensureServe did not poll until readiness (%d calls)", calls)
	}
}

// A zero-cp of this build that answers is kept: nothing starts or restarts.
func TestEnsureServeKeepsMatchingZeroCP(t *testing.T) {
	s := &serveStub{up: true, unit: true, version: Version()}
	stubServe(t, s)
	if err := ensureServe(); err != nil {
		t.Fatal(err)
	}
	if s.restarted || s.started {
		t.Fatal("a matching zero-cp was replaced")
	}
}

// An old zero-cp under the unit is restarted, not kept.
func TestEnsureServeRestartsOldZeroCP(t *testing.T) {
	s := &serveStub{up: true, unit: true, version: "0ldbuild"}
	stubServe(t, s)
	if err := ensureServe(); err != nil {
		t.Fatalf("an old zero-cp under the unit was not replaced: %v", err)
	}
	if !s.restarted {
		t.Fatal("the unit was not restarted")
	}
}

// An old detached zero-cp cannot be restarted by zero: it refuses with the command.
func TestEnsureServeRefusesOldDetachedZeroCP(t *testing.T) {
	s := &serveStub{up: true, unit: false, version: "0ldbuild"}
	stubServe(t, s)
	err := ensureServe()
	if err == nil || !strings.Contains(err.Error(), "pkill -x zero-cp") {
		t.Fatalf("want a refusal with the stop command, got %v", err)
	}
	if s.restarted || s.started {
		t.Fatal("zero started or restarted a zero-cp it refused")
	}
}

// Nothing answers: zero starts zero-cp.
func TestEnsureServeStartsWhenDown(t *testing.T) {
	s := &serveStub{unit: true, version: Version()}
	stubServe(t, s)
	if err := ensureServe(); err != nil {
		t.Fatal(err)
	}
	if !s.started {
		t.Fatal("zero-cp was not started")
	}
}

// Every operation that reaches zero-cp checks its build, not only a sandbox
// with a forge: a stale zero-cp under the unit is restarted by the health check.
func TestCheckHealthReplacesOtherBuild(t *testing.T) {
	s := &serveStub{up: true, unit: true, version: "0ldbuild"}
	stubServe(t, s)
	if err := checkHealth(Health{APIVersion: APIVersion, ZeroVersion: "0ldbuild"}); err != nil {
		t.Fatalf("a stale zero-cp under the unit was not replaced: %v", err)
	}
	if !s.restarted {
		t.Fatal("the health check did not restart the unit")
	}
}

// A matching build passes the health check without a restart.
func TestCheckHealthKeepsMatchingBuild(t *testing.T) {
	s := &serveStub{up: true, unit: true, version: Version()}
	stubServe(t, s)
	if err := checkHealth(Health{APIVersion: APIVersion, ZeroVersion: Version()}); err != nil {
		t.Fatal(err)
	}
	if s.restarted || s.started {
		t.Fatal("a matching zero-cp was replaced")
	}
}

// A stale detached zero-cp is refused with the stop command, for every operation.
func TestCheckHealthRefusesOldDetached(t *testing.T) {
	s := &serveStub{up: true, unit: false, version: "0ldbuild"}
	stubServe(t, s)
	err := checkHealth(Health{APIVersion: APIVersion, ZeroVersion: "0ldbuild"})
	if err == nil || !strings.Contains(err.Error(), "pkill -x zero-cp") {
		t.Fatalf("want a refusal with the stop command, got %v", err)
	}
}
