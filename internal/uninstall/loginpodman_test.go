package uninstall

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// uninstall removes exactly the login user's podman files zero recorded, and
// leaves a file zero did not write (the user's own policy) alone.
func TestLoginPodmanRemovesOnlyRecorded(t *testing.T) {
	dir := fixture(t)
	home := filepath.Join(dir, "home")
	cdir := filepath.Join(home, ".config", "containers")
	touch(t, filepath.Join(cdir, "containers.conf"))
	touch(t, filepath.Join(cdir, "policy.json"))
	if err := os.WriteFile(filepath.Join(VarDir, "login-podman"), []byte("conf\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	e := &env{out: &out, root: true, login: "alice", home: home}
	if err := e.loginPodman(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cdir, "containers.conf")); !os.IsNotExist(err) {
		t.Errorf("recorded containers.conf still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cdir, "policy.json")); err != nil {
		t.Errorf("policy.json was not recorded, must stay: %v", err)
	}
}

func TestLoginPodmanNoRecord(t *testing.T) {
	dir := fixture(t)
	var out bytes.Buffer
	e := &env{out: &out, root: true, login: "alice", home: filepath.Join(dir, "home")}
	if err := e.loginPodman(); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Errorf("nothing recorded, nothing printed: %q", out.String())
	}
}

// uninstall's plan names what it will remove for the login user before it asks.
func TestPlanNamesLoginPodman(t *testing.T) {
	dir := fixture(t)
	if err := os.WriteFile(filepath.Join(VarDir, "login-podman"), []byte("conf\npolicy\nlinger\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := &env{root: true, login: "alice", home: filepath.Join(dir, "home")}
	if p := e.plan(false, nil, nil); !bytes.Contains([]byte(p), []byte("conf, policy, linger")) {
		t.Errorf("plan does not name the login user's podman pieces: %q", p)
	}
}
