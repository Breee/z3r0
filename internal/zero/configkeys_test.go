package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// One key table (#404): an unknown key is refused with the nearest known key.
func TestConfigUnknownKeySuggestsNearest(t *testing.T) {
	setupConfig(t, "workspaces:\n  app:\n    directories: [/src/app]\n", "")
	err := ConfigCommand(&strings.Builder{}, "app", false, false, "set", []string{"network.alow", "x"})
	if err == nil || !strings.Contains(err.Error(), "did you mean network.allow") {
		t.Fatalf("err = %v; want a suggestion for network.allow", err)
	}
}

// Wrong level is refused and names the right command (the design's example).
func TestConfigWrongLevelNamesRightCommand(t *testing.T) {
	setupConfig(t, "workspaces:\n  app:\n    directories: [/src/app]\n", "")
	err := ConfigCommand(&strings.Builder{}, "app", true, false, "set", []string{"model", "x"})
	if err == nil || !strings.Contains(err.Error(), "zero -w app config set model") {
		t.Fatalf("err = %v; want the -w form for model, naming the workspace", err)
	}
	err = ConfigCommand(&strings.Builder{}, "app", false, false, "set", []string{"providers", "openai"})
	if err == nil || !strings.Contains(err.Error(), "zero config set --global providers") {
		t.Fatalf("err = %v; want the --global form for providers", err)
	}
}

// add and remove work on lists; on a single value they are refused.
func TestConfigAddRemoveLists(t *testing.T) {
	setupConfig(t, "", "workspaces:\n  mine:\n    directories: [/src/mine]\n    model: \"\"\n")
	var out strings.Builder
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(ConfigCommand(&out, "mine", false, false, "add", []string{"network.allow", "a.test"}))
	must(ConfigCommand(&out, "mine", false, false, "add", []string{"network.allow", "b.test", "a.test"}))
	must(ConfigCommand(&out, "mine", false, false, "remove", []string{"network.allow", "a.test"}))
	var got strings.Builder
	must(ConfigCommand(&got, "mine", false, false, "get", []string{"network.allow"}))
	if got.String() != "b.test\n" {
		t.Errorf("network.allow = %q; want b.test only", got.String())
	}
	if err := ConfigCommand(&out, "mine", false, false, "add", []string{"model", "x"}); err == nil || !strings.Contains(err.Error(), "config set") {
		t.Errorf("add on a single value: %v", err)
	}
	if err := ConfigCommand(&out, "mine", false, false, "remove", []string{"model", "x"}); err == nil || !strings.Contains(err.Error(), "config unset") {
		t.Errorf("remove on a single value: %v", err)
	}
}

// unset removes a key; list shows what is left.
func TestConfigUnsetAndList(t *testing.T) {
	setupConfig(t, "", "workspaces:\n  mine:\n    directories: [/src/mine]\n    policy:\n      network:\n        allow: [a.test]\n")
	var out strings.Builder
	if err := ConfigCommand(&out, "mine", false, false, "unset", []string{"network.allow"}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(workspace.LocalPath())
	if strings.Contains(string(b), "a.test") {
		t.Errorf("unset kept the list:\n%s", b)
	}
	var list strings.Builder
	if err := ConfigCommand(&list, "mine", false, false, "list", nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(list.String(), "network.allow") {
		t.Errorf("list shows an unset key: %q", list.String())
	}
}

// A machine-local change that the config refuses is rolled back: the file
// keeps its content (no half-written config).
func TestConfigLocalChangeRolledBack(t *testing.T) {
	local := "workspaces:\n  mine:\n    directories: [/src/mine]\n"
	setupConfig(t, "", local)
	if err := ConfigCommand(&strings.Builder{}, "mine", false, false, "set", []string{"model", "nope"}); err == nil {
		t.Fatal("a model the workspace does not list was accepted")
	}
	b, _ := os.ReadFile(workspace.LocalPath())
	if string(b) != local {
		t.Errorf("local.yaml changed after a refused change:\n%s", b)
	}
}

// Global keys are refused before any git step when the value is bad.
func TestConfigGlobalValueChecked(t *testing.T) {
	setupConfig(t, "workspaces:\n  app:\n    directories: [/src/app]\n", "")
	if err := ConfigCommand(&strings.Builder{}, "", true, false, "set", []string{"parts.models", "nope"}); err == nil || !strings.Contains(err.Error(), "unknown value") {
		t.Errorf("parts.models nope: %v", err)
	}
	if err := ConfigCommand(&strings.Builder{}, "", true, false, "set", []string{"providers", "bogus"}); err == nil || !strings.Contains(err.Error(), "unknown provider") {
		t.Errorf("providers bogus: %v", err)
	}
}

// A drop-in workspace is edited at the top level of its own file.
func TestConfigKeyPathInDropin(t *testing.T) {
	setupConfig(t, "", "")
	dir := filepath.Dir(workspace.Path())
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(dir, "workspaces.d"), 0o700))
	file := filepath.Join(dir, "workspaces.d", "app.yaml")
	must(os.WriteFile(file, []byte("directories: [/src/app]\n"), 0o600))
	k, _ := find("network.allow")
	f, at, local := keyFile(k, "app")
	if f != file || local || len(at) != 0 {
		t.Fatalf("keyFile = %s %v %v; want the drop-in file top level", f, at, local)
	}
	if got := keyPath(k, at); strings.Join(got, ".") != "policy.network.allow" {
		t.Errorf("path %v", got)
	}
}

// build and endpoints are nested blocks, not set keys: the refusal names edit (ADR 0099).
func TestConfigSetBuildRefusedWithEditHint(t *testing.T) {
	setupConfig(t, "workspaces:\n  app:\n    directories: [/src/app]\n", "")
	for _, k := range []string{"build", "endpoints"} {
		err := ConfigCommand(&strings.Builder{}, "app", false, false, "set", []string{k, "."})
		if err == nil || !strings.Contains(err.Error(), "config edit") {
			t.Fatalf("%s: want refusal naming config edit, got %v", k, err)
		}
	}
}
