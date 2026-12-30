package zero

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// fakeSpire writes a spire-server stand-in. It lists entries from list (one
// JSON object per line of entries) and logs deletes to a file. When down is
// set it fails every call, like an unreachable server.
func fakeSpire(t *testing.T, down bool) (logFile string) {
	t.Helper()
	dir := t.TempDir()
	logFile = filepath.Join(dir, "calls.log")
	fail := ""
	if down {
		fail = "echo 'connection refused' >&2; exit 1"
	}
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + logFile + "\n" + fail + "\n" +
		"case \"$*\" in\n" +
		"  *'entry show'*) echo '{\"entries\":[{\"id\":\"e-stale\",\"spiffe_id\":{\"path\":\"/openshell/sandbox/s1\"}}]}' ;;\n" +
		"esac\n"
	bin := filepath.Join(dir, "spire-server")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	paths := filepath.Join(dir, "paths")
	os.WriteFile(paths, []byte("spire_server="+bin+"\ntrust_domain=example.org\n"), 0o600)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	old := identityPathsFile
	identityPathsFile = paths
	t.Cleanup(func() { identityPathsFile = old })
	return logFile
}

// identityOff sets the marker to a file that does not exist.
func identityOff(t *testing.T) {
	t.Helper()
	old := identityMarker
	identityMarker = filepath.Join(t.TempDir(), "on")
	t.Cleanup(func() { identityMarker = old })
}

func identityOnMarker(t *testing.T) {
	t.Helper()
	old := identityMarker
	identityMarker = filepath.Join(t.TempDir(), "on")
	os.WriteFile(identityMarker, nil, 0o600)
	t.Cleanup(func() { identityMarker = old })
}

func stateSandbox(t *testing.T, name string) *Sandbox {
	t.Helper()
	s := &Sandbox{Name: name, State: filepath.Join(core.StateRoot(), name)}
	os.MkdirAll(s.State, 0o700)
	s.write("identity.entry", "e-stale", 0o600)
	s.write("identity.id", "s1", 0o600)
	return s
}

// The identity part is off after the sandbox was made with it on: rm's drop
// must succeed and delete the entry (the server is reachable).
func TestDropIdentityPartOffDeletesEntry(t *testing.T) {
	calls := fakeSpire(t, false)
	identityOff(t)
	s := stateSandbox(t, "zero-s1")
	if err := s.dropIdentity(); err != nil {
		t.Fatalf("drop with identity off: %v", err)
	}
	log, _ := os.ReadFile(calls)
	if !strings.Contains(string(log), "entry delete -entryID e-stale") {
		t.Fatalf("entry not deleted; spire calls:\n%s", log)
	}
	if s.read("identity.entry") != "" {
		t.Error("identity.entry kept after a successful delete")
	}
	if _, err := os.Stat(identityPendingFile()); err == nil {
		t.Error("pending record written although the delete worked")
	}
}

// The server is unreachable: rm's drop does not fail, the entry is recorded
// as pending outside the sandbox dir, and zero ps lists it.
func TestDropIdentityServerDownKeepsPending(t *testing.T) {
	fakeSpire(t, true)
	identityOff(t)
	s := stateSandbox(t, "zero-s1")
	if err := s.dropIdentity(); err != nil {
		t.Fatalf("drop with server down must not refuse: %v", err)
	}
	pend, _ := readPending()
	if len(pend) != 1 || pend[0].ID != "e-stale" || pend[0].SpiffeID.Path != "/openshell/sandbox/s1" {
		t.Fatalf("pending = %+v", pend)
	}
	// the sandbox dir is removed by rm; the pending record must not be in it
	if !strings.HasPrefix(identityPendingFile(), filepath.Join(core.StateRoot(), "identity")) {
		t.Fatalf("pending file %s is not in the identity state dir", identityPendingFile())
	}
	// the server is down: the error is a warning, the pending entry is still listed
	orphans, _ := identityOrphans(nil)
	if len(orphans) != 1 || !strings.Contains(orphans[0], "e-stale") || !strings.Contains(orphans[0], "pending") {
		t.Fatalf("pending entry not listed: %v", orphans)
	}
}

// A later drop, with the server back, deletes the pending entry and clears
// the record.
func TestPendingRetriedAndCleared(t *testing.T) {
	calls := fakeSpire(t, false)
	identityOff(t)
	if err := addPending("e-stale", "/openshell/sandbox/s1"); err != nil {
		t.Fatal(err)
	}
	other := stateSandbox(t, "zero-other")
	if err := other.dropIdentity(); err != nil {
		t.Fatalf("drop: %v", err)
	}
	log, _ := os.ReadFile(calls)
	if !strings.Contains(string(log), "entry delete -entryID e-stale") {
		t.Fatalf("pending entry not retried:\n%s", log)
	}
	if left, _ := readPending(); len(left) != 0 {
		t.Errorf("pending not cleared: %+v", left)
	}
}

// With the identity part on and the server down, zero ps still lists the
// pending entry, and the caller of identityOrphans gets no error for it.
func TestOrphansWithPendingWhenServerDown(t *testing.T) {
	fakeSpire(t, true)
	identityOnMarker(t)
	if err := addPending("e-stale", "/openshell/sandbox/s1"); err != nil {
		t.Fatal(err)
	}
	orphans, err := identityOrphans(nil)
	if err == nil {
		t.Fatal("want the server error as a warning")
	}
	if len(orphans) != 1 || !strings.Contains(orphans[0], "e-stale") {
		t.Fatalf("pending entry lost when the server is down: %v", orphans)
	}
}

// Two concurrent adds must both survive (the read-modify-write is locked).
func TestConcurrentAddPendingKeepsAll(t *testing.T) {
	fakeSpire(t, true)
	identityOff(t)
	const n = 40
	done := make(chan error, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			done <- addPending(fmt.Sprintf("e-%02d", i), "/openshell/sandbox/s"+fmt.Sprint(i))
		}(i)
	}
	for i := 0; i < n; i++ {
		if err := <-done; err != nil {
			t.Fatalf("addPending: %v", err)
		}
	}
	pend, err := readPending()
	if err != nil {
		t.Fatal(err)
	}
	if len(pend) != n {
		t.Fatalf("%d of %d pending entries survived concurrent adds", len(pend), n)
	}
}

// A sandbox whose delete fails goes to pending with the sandbox ID in the
// SPIFFE path, the same path zero ps and the SPIRE listing use.
func TestPendingUsesSandboxID(t *testing.T) {
	fakeSpire(t, true)
	identityOff(t)
	s := stateSandbox(t, "zero-s1")
	s.write("identity.id", "s1", 0o600)
	if err := s.dropIdentity(); err != nil {
		t.Fatal(err)
	}
	pend, _ := readPending()
	if len(pend) != 1 || pend[0].SpiffeID.Path != "/openshell/sandbox/s1" {
		t.Fatalf("pending path = %+v; want /openshell/sandbox/<sandbox ID>", pend)
	}
}

// With the identity part off there is no socket: a pending entry is listed
// once, and no SPIRE socket error comes back for the caller to print (#469).
func TestOrphansIdentityOffNoSocketError(t *testing.T) {
	fakeSpire(t, true)
	old := identityMarker
	identityMarker = filepath.Join(t.TempDir(), "absent")
	t.Cleanup(func() { identityMarker = old })
	if err := addPending("e-stale", "/openshell/sandbox/s1"); err != nil {
		t.Fatal(err)
	}
	orphans, err := identityOrphans(nil)
	if err != nil {
		t.Fatalf("identity off must not query the server: %v", err)
	}
	if len(orphans) != 1 || !strings.Contains(orphans[0], "e-stale") {
		t.Fatalf("pending entry not listed once: %v", orphans)
	}
}

// An entry deleted by hand in SPIRE: the server is reachable and no longer
// lists it, so zero ps clears the pending record (#406).
func TestPendingClearedWhenDeletedByHand(t *testing.T) {
	fakeSpire(t, false)
	identityOnMarker(t)
	if err := addPending("e-gone", "/openshell/sandbox/s9"); err != nil {
		t.Fatal(err)
	}
	orphans, err := identityOrphans(nil)
	if err != nil {
		t.Fatal(err)
	}
	if left, _ := readPending(); len(left) != 0 {
		t.Errorf("pending kept after hand delete: %+v", left)
	}
	for _, o := range orphans {
		if strings.Contains(o, "e-gone") {
			t.Errorf("deleted entry still listed: %s", o)
		}
	}
}

// Delete of an entry that is already gone (NotFound) counts as deleted.
func TestDeleteEntryNotFoundIsDeleted(t *testing.T) {
	err := fmt.Errorf("exit status 1: Error: entry not found")
	if !notFound(err) {
		t.Fatal("NotFound not recognised")
	}
}

// The server is down: the prune must keep the pending record (it cannot tell
// whether the entry is gone).
func TestPendingKeptWhenServerDown(t *testing.T) {
	fakeSpire(t, true)
	identityOnMarker(t)
	if err := addPending("e-stale", "/openshell/sandbox/s1"); err != nil {
		t.Fatal(err)
	}
	identityOrphans(nil)
	if left, _ := readPending(); len(left) != 1 || left[0].ID != "e-stale" {
		t.Fatalf("pending dropped while the server is down: %+v", left)
	}
}

// deleteEntry with the entry listed but the delete answering NotFound counts
// as deleted: the fake lists e-stale, and its delete fails with NotFound.
func TestDeleteEntryNotFoundThroughSpire(t *testing.T) {
	calls := fakeSpire(t, false)
	bin := identityPaths().SpireServer
	script := "#!/bin/sh\n" +
		"echo \"$*\" >> " + calls + "\n" +
		"case \"$*\" in\n" +
		"  *'entry show'*) echo '{\"entries\":[{\"id\":\"e-stale\",\"spiffe_id\":{\"path\":\"/openshell/sandbox/s1\"}}]}' ;;\n" +
		"  *'entry delete'*) echo 'Error: entry not found' >&2; exit 1 ;;\n" +
		"esac\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := deleteEntry("e-stale", "zero-s1"); err != nil {
		t.Fatalf("NotFound on delete must count as deleted: %v", err)
	}
}
