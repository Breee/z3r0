package zero

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A config that does not load must not be reported as a Copilot sign-in
// failure (#449): doctor shows the config error instead.
func TestDoctorShowsConfigErrorNotCopilot(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir) // no opencode, so a Copilot check would fail
	if err := os.MkdirAll(filepath.Join(dir, "zero"), 0o755); err != nil {
		t.Fatal(err)
	}
	// provider_keys in the team file is refused: the config does not load.
	cfg := "provider_keys:\n  mine: echo x\n"
	if err := os.WriteFile(filepath.Join(dir, "zero", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	_ = Doctor(&out)
	s := out.String()
	if strings.Contains(s, "model sign-in") {
		t.Errorf("a config that does not load gets a Copilot line:\n%s", s)
	}
	if !strings.Contains(s, "FAIL  config:") {
		t.Errorf("no config FAIL:\n%s", s)
	}
}

// A workspace set where every workspace takes its models from the proxy needs
// no Copilot sign-in (#449).
func TestDoctorNoCopilotWhenProxyOnly(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("XDG_STATE_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	if err := os.MkdirAll(filepath.Join(dir, "zero"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := "endpoints:\n  - name: mine\n    base_url: https://litellm.example.com\nworkspaces:\n  demo:\n    directories: [" + dir + "]\n    models: [\"mine/*\"]\n"
	if err := os.WriteFile(filepath.Join(dir, "zero", "config.yaml"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	// the endpoint key command is machine-local (provider_keys is never team config)
	if err := os.WriteFile(filepath.Join(dir, "zero", "local.yaml"), []byte("litellm: https://llm.example.com\nprovider_keys:\n  mine: echo x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	_ = Doctor(&out)
	if !strings.Contains(out.String(), "na    model sign-in: every workspace uses the AI model service") {
		t.Errorf("proxy-only config does not report na:\n%s", out.String())
	}
}
