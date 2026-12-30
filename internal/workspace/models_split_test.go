package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The documented split (ADR 0105): the team config lists a workspace's models,
// the personal local.yaml names the external LiteLLM. Load must accept it: the
// models check runs after the personal file is merged.
func TestModelsInTeamConfigAcceptedWhenLiteLLMIsPersonal(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	team := "workspaces:\n  app:\n    directories: [/src/app]\n    models: [\"github_copilot/*\"]\nproviders: [github_copilot]\n"
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(team), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(LocalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LocalPath(), []byte("litellm: https://llm.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatalf("models in the team config refused with litellm in local.yaml: %v", err)
	}
	if c.LiteLLM != "https://llm.example.com" {
		t.Errorf("LiteLLM = %q", c.LiteLLM)
	}
	// Without litellm anywhere, the same team file is still refused by name.
	os.Remove(LocalPath())
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "models needs litellm") {
		t.Errorf("models without litellm: %v", err)
	}
}

// A save of local.yaml keeps the personal litellm (ADR 0105). Before the fix
// saveLocal dropped it, so the next save left a team workspace with models and
// no endpoint, and the next Load refused the config.
func TestSaveLocalKeepsPersonalLiteLLM(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte("providers: [openrouter]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(LocalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LocalPath(), []byte("litellm: https://llm.example.com\nprovider_keys: {openrouter: \"pass show k\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	c.ProviderKeys["openrouter"] = "pass show k2"
	if err := c.saveLocal(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(LocalPath())
	if !strings.Contains(string(b), "litellm: https://llm.example.com") {
		t.Fatalf("save dropped the personal litellm:\n%s", b)
	}
}
