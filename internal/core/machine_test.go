package core

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func useMachineIDFile(t *testing.T) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "state", "machine-id")
	old := machineIDFile
	machineIDFile = func() string { return f }
	t.Cleanup(func() { machineIDFile = old })
	return f
}

func TestMachineIDMadeOnceAndKept(t *testing.T) {
	f := useMachineIDFile(t)
	id, err := MachineID()
	if err != nil || !machineIDRe.MatchString(id) {
		t.Fatalf("first: %q, %v", id, err)
	}
	if fi, err := os.Stat(f); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode: %v, %v", fi, err)
	}
	again, err := MachineID()
	if err != nil || again != id {
		t.Fatalf("second: %q, %v, want %q", again, err, id)
	}
}

func TestMachineIDConcurrent(t *testing.T) {
	useMachineIDFile(t)
	var wg sync.WaitGroup
	ids := make([]string, 64)
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := MachineID()
			if err != nil {
				t.Error(err)
			}
			ids[i] = id
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("different ids: %v", ids)
		}
	}
}

func TestMachineIDRefusesGarbage(t *testing.T) {
	f := useMachineIDFile(t)
	os.MkdirAll(filepath.Dir(f), 0o700)
	for _, body := range []string{"", "xyz", "0123456789abcdeg", "0123456789abcdef0"} {
		os.WriteFile(f, []byte(body), 0o600)
		if _, err := MachineID(); err == nil || !strings.Contains(err.Error(), "does not hold a machine id; remove it") {
			t.Errorf("%q: got %v", body, err)
		}
	}
}
