package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An old config with parts: {} (ADR 0105 removed the key) must not fail with a
// raw decoder error: it names the line to delete and the command that fixes it.
func TestOldPartsKeyNamesTheFix(t *testing.T) {
	cases := map[string]string{
		"team":  "parts: {}\nworkspaces:\n  app:\n    directories: [/src/app]\n",
		"local": "parts:\n  models: llm\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			target := Path()
			if name == "local" {
				target = LocalPath()
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := Load()
			if err == nil {
				t.Fatal("a config with parts loaded")
			}
			for _, want := range []string{"parts key was removed", "zero config set --global litellm"} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error lacks %q: %v", want, err)
				}
			}
			if strings.Contains(err.Error(), "not found in type") {
				t.Errorf("raw decoder error leaked: %v", err)
			}
		})
	}
}
