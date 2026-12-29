package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The refusal names both files and the steps; following them by hand makes
// the config load again (#430). Endpoint names work from local.yaml.
func TestTeamProviderKeysRefusalSteps(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	team := "parts:\n  models: llm\nendpoints: [{name: mine, base_url: \"https://llm.example.org\"}]\nprovider_keys: {mine: \"pass show mine\"}\nworkspaces:\n  app:\n    directories: [/src/app]\n"
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(team), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Load()
	if err == nil {
		t.Fatal("a team config with provider_keys loaded")
	}
	msg := err.Error()
	for _, want := range []string{Path(), LocalPath(), "1. Put the provider_keys block", "2. Delete the provider_keys block", "3. Run: zero config list --global"} {
		if !strings.Contains(msg, want) {
			t.Errorf("refusal lacks %q:\n%s", want, msg)
		}
	}

	// the steps by hand: local.yaml gets the block, the team file loses it
	if err := os.MkdirAll(filepath.Dir(LocalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(LocalPath(), []byte("provider_keys: {mine: \"pass show mine\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(strings.Replace(team, "provider_keys: {mine: \"pass show mine\"}\n", "", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatalf("after the steps the config does not load: %v", err)
	}
	if c.ProviderKeys["mine"] == "" {
		t.Fatal("the endpoint key is not loaded from local.yaml")
	}
	if c.ProviderKeys["mine"] != "pass show mine" {
		t.Errorf("local provider key for endpoint mine not read: %v", c.ProviderKeys)
	}
}
