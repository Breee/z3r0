package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestEnsureUidmapSetuid runs the embedded install script's ensure_uidmap_setuid
// against fake newuidmap/newgidmap: a binary without the setuid bit gets it,
// one that already has it is left alone (ADR 0042).
func TestEnsureUidmapSetuid(t *testing.T) {
	start := strings.Index(installScript, "ensure_uidmap_setuid() {")
	if start < 0 {
		t.Fatal("ensure_uidmap_setuid not in install script")
	}
	end := strings.Index(installScript[start:], "\n}\n")
	if end < 0 {
		t.Fatal("cannot find end of ensure_uidmap_setuid")
	}
	fn := installScript[start : start+end+3]

	dir := t.TempDir()
	uid := filepath.Join(dir, "newuidmap")
	gid := filepath.Join(dir, "newgidmap")
	for _, p := range []string{uid, gid} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(gid, 0o755|os.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	cmd := exec.Command(sh, "-c", fn+"\nensure_uidmap_setuid\n")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ensure_uidmap_setuid: %v\n%s", err, out)
	}
	for _, p := range []string{uid, gid} {
		fi, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode()&os.ModeSetuid == 0 {
			t.Errorf("%s is not setuid after ensure_uidmap_setuid", p)
		}
	}
}
