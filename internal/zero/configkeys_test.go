package zero

import (
	"github.com/Breee/z3r0/internal/core"
	"net/http"
	"net/http/httptest"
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
	err = ConfigCommand(&strings.Builder{}, "app", false, false, "set", []string{"litellm", "https://llm.example.com"})
	if err == nil || !strings.Contains(err.Error(), "zero config set --global litellm") {
		t.Fatalf("err = %v; want the --global form for litellm", err)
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
	if err := ConfigCommand(&strings.Builder{}, "", true, false, "set", []string{"parts.models", "llm"}); err == nil {
		t.Error("parts.models accepted: the key is gone (ADR 0105)")
	}
	if err := ConfigCommand(&strings.Builder{}, "", true, false, "set", []string{"mcp_tokens.Bad_Name", "x"}); err == nil {
		t.Error("an invalid MCP server name accepted as a token key")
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

// litellm is refused at set time unless it is https, or http to loopback.
func TestConfigLiteLLMURLChecked(t *testing.T) {
	setupConfig(t, "", "")
	for _, bad := range []string{"http://10.0.0.5:4000", "ftp://llm.example.com", "llm.example.com", "https://u:p@llm.example.com"} {
		if err := ConfigCommand(&strings.Builder{}, "", true, false, "set", []string{"litellm", bad}); err == nil || !strings.Contains(err.Error(), "litellm") {
			t.Errorf("litellm %q accepted at set time: %v", bad, err)
		}
	}
	for _, good := range []string{"https://llm.example.com", "http://127.0.0.1:4000", "http://localhost:4000"} {
		if err := ConfigCommand(&strings.Builder{}, "", true, false, "set", []string{"litellm", good}); err != nil {
			t.Errorf("litellm %q refused: %v", good, err)
		}
	}
}

// The URL rule holds at set time and at use time (a hand-edited local.yaml).
func TestLiteLLMURLRuleEdges(t *testing.T) {
	for _, bad := range []string{`http://127.0.0.1\@evil`, "http://127.0.0.1@evil", `https://evil\x`, "http://10.0.0.5:4000"} {
		if core.CheckLiteLLMURL(bad) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	for _, good := range []string{"http://[::1]:4000", "http://[::1]", "https://llm.example.com/x"} {
		if err := core.CheckLiteLLMURL(good); err != nil {
			t.Errorf("%q refused: %v", good, err)
		}
	}
}

func TestGateLLMRefusesBadURLAtUse(t *testing.T) {
	setupConfig(t, "", "litellm: \"http://10.0.0.5:4000\"\n")
	w := httptest.NewRecorder()
	gs := &gateSession{state: t.TempDir()}
	os.WriteFile(filepath.Join(gs.state, extKeyFile), []byte("k"), 0o600)
	gateLLM(w, httptest.NewRequest("POST", "/llm/v1/x", nil), gs, "/"+llmPrefix+"v1/x")
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "plain") && !strings.Contains(w.Body.String(), "loopback") {
		t.Fatalf("code %d body %q; want refusal at use", w.Code, w.Body.String())
	}
}
