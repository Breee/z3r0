package uninstall

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fixture points install's paths at a temp dir and returns it.
func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	BinDir = filepath.Join(dir, "bin")
	EtcDir = filepath.Join(dir, "etc-zero")
	VarDir = filepath.Join(dir, "var-zero")
	for _, d := range []string{BinDir, EtcDir, VarDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func touch(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func gone(p string) bool {
	_, err := os.Lstat(p)
	return os.IsNotExist(err)
}

func TestConfirmNeedsYes(t *testing.T) {
	var out bytes.Buffer
	if err := confirm(&out, strings.NewReader("no\n"), "plan\n"); err == nil {
		t.Fatal("a no must stop the run")
	}
	if err := confirm(&out, strings.NewReader("yes\n"), "plan\n"); err != nil {
		t.Fatalf("yes: %v", err)
	}
	if err := confirm(&out, strings.NewReader(""), "plan\n"); err == nil {
		t.Fatal("no input must stop the run")
	}
	if !strings.Contains(out.String(), "Type yes to continue") {
		t.Errorf("prompt missing: %q", out.String())
	}
}

func TestPlanNamesPurgeData(t *testing.T) {
	e := &env{root: true, login: "alice", home: "/home/alice"}
	keep := e.plan(false, nil, nil)
	if !strings.Contains(keep, "stay") || strings.Contains(keep, "--purge also deletes") {
		t.Errorf("without purge the plan must keep user data: %q", keep)
	}
	purge := e.plan(true, nil, []string{"alpha", "beta"})
	for _, want := range []string{"--purge also deletes", "alpha, beta", "sandboxes", "~/.config/zero"} {
		if !strings.Contains(purge, want) {
			t.Errorf("purge plan lacks %q: %q", want, purge)
		}
	}
}

func TestRemoveIsIdempotentAndSaysWhat(t *testing.T) {
	dir := fixture(t)
	p := filepath.Join(BinDir, "zero")
	touch(t, p)
	var out bytes.Buffer
	e := &env{out: &out, root: true}
	if err := e.remove(p, "zero"); err != nil {
		t.Fatal(err)
	}
	if !gone(p) || !strings.Contains(out.String(), "removed zero") || e.count != 1 {
		t.Fatalf("first run: gone=%v out=%q count=%d", gone(p), out.String(), e.count)
	}
	// second run: nothing there, nothing printed, no error
	out.Reset()
	e.count = 0
	if err := e.remove(p, "zero"); err != nil || out.Len() != 0 || e.count != 0 {
		t.Fatalf("second run: err=%v out=%q count=%d", err, out.String(), e.count)
	}
	_ = dir
}

func TestSetupStateRemovesSetupKeepsInputUntilPurge(t *testing.T) {
	fixture(t)
	for _, f := range setupFiles {
		touch(t, filepath.Join(VarDir, f))
	}
	input := filepath.Join(VarDir, "input", "x")
	touch(t, input)

	var out bytes.Buffer
	e := &env{out: &out, root: true}
	if err := e.setupState(); err != nil {
		t.Fatal(err)
	}
	for _, f := range setupFiles {
		if !gone(filepath.Join(VarDir, f)) {
			t.Errorf("%s kept without purge", f)
		}
	}
	if gone(input) {
		t.Error("input staging copy removed without --purge")
	}
	if _, err := os.Stat(VarDir); err != nil {
		t.Error("var dir removed while input copies stay")
	}

	// purge removes the input copies and the empty var dir
	e = &env{out: &out, root: true, purge: true}
	if err := e.setupState(); err != nil {
		t.Fatal(err)
	}
	if !gone(VarDir) {
		t.Error("var dir not removed after purge")
	}
	// running again on a clean computer: no error, nothing printed
	out.Reset()
	e = &env{out: &out, root: true, purge: true}
	if err := e.setupState(); err != nil || out.Len() != 0 {
		t.Fatalf("second run: err=%v out=%q", err, out.String())
	}
}

func TestPurgeUserRemovesConfigAndState(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_STATE_HOME", "")
	cfg := filepath.Join(home, ".config", "zero", "config.yaml")
	state := filepath.Join(home, ".local", "state", "zero", "z-0123456789ab", "x")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("workspaces: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	touch(t, state)

	var out bytes.Buffer
	e := &env{out: &out, root: false, purge: true, login: "alice", home: home}
	// no sudo; no workspaces to delete, so no runAs is needed
	if err := e.removeUserData(); err != nil {
		t.Fatal(err)
	}
	if !gone(filepath.Join(home, ".config", "zero")) || !gone(filepath.Join(home, ".local", "state", "zero")) {
		t.Fatalf("user data stayed: %s", out.String())
	}
	out.Reset()
	if err := e.removeUserData(); err != nil || out.Len() != 0 {
		t.Fatalf("second run: err=%v out=%q", err, out.String())
	}
}

func TestPlanOnlyNamesUserWhenRoot(t *testing.T) {
	e := &env{root: false, login: "alice"}
	if strings.Contains(e.plan(false, nil, nil), "sandbox services") {
		t.Error("a non-root plan must not promise host removal")
	}
}

func TestUnigetToolsRemoveRecordWhenNothingInstalled(t *testing.T) {
	fixture(t)
	// no uniget on PATH answers for a tool: the record is still removed
	touch(t, filepath.Join(VarDir, "uniget"))
	t.Setenv("PATH", t.TempDir())
	var out bytes.Buffer
	e := &env{out: &out, root: true}
	if err := e.unigetTools(); err != nil {
		t.Fatalf("unigetTools with no uniget: %v", err)
	}
	if !gone(filepath.Join(VarDir, "uniget")) {
		t.Error("record kept")
	}
	if e.count != 1 {
		t.Errorf("count = %d, want 1 (the record only)", e.count)
	}
}

func TestPlanListsEverySandboxBeforeConfirm(t *testing.T) {
	sbs := []sandbox{
		{gw: "openshell", id: "z-aaaaaaaaaaaa", ws: "web"},
		{gw: "openshell-vm", id: "z-bbbbbbbbbbbb"},
	}
	e := &env{root: true, login: "alice"}
	p := e.plan(false, sbs, nil)
	for _, want := range []string{
		"z-aaaaaaaaaaaa on gateway openshell (workspace web)",
		"z-bbbbbbbbbbbb on gateway openshell-vm (no workspace known",
		"not pushed is lost",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("plan lacks %q:\n%s", want, p)
		}
	}
}

func TestGatewayRegistrationsSecondRunIsClean(t *testing.T) {
	fixture(t)
	home := t.TempDir()
	// leftover from a first run: mtls files, no metadata.json, so
	// openshell gateway remove would fail; the run must delete the files only
	dir := filepath.Join(home, ".config", "openshell", "gateways", "openshell")
	for _, f := range []string{"ca.crt", "tls.crt", "tls.key"} {
		touch(t, filepath.Join(dir, "mtls", f))
	}
	var out bytes.Buffer
	e := &env{out: &out, root: false, login: "alice", home: home}
	if err := e.gatewayRegistrations(); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if !gone(dir) {
		t.Fatal("leftover gateway dir kept")
	}
	if !strings.Contains(out.String(), "removed leftover OpenShell gateway files") {
		t.Errorf("removal not printed: %q", out.String())
	}
	out.Reset()
	if err := e.gatewayRegistrations(); err != nil || out.Len() != 0 {
		t.Fatalf("third run: err=%v out=%q", err, out.String())
	}
}

// The purge removes each workspace with the form the CLI accepts: the name
// is the argument of rm (live: "workspace rm -y NAME" stopped the purge halfway).
func TestPurgeWorkspaceRmUsesDashW(t *testing.T) {
	got := workspaceRmArgs("/usr/local/bin/zero", "z207proof")
	want := []string{"/usr/local/bin/zero", "workspace", "rm", "z207proof", "-y"}
	if !slices.Equal(got, want) {
		t.Fatalf("argv %v, want %v", got, want)
	}
}
