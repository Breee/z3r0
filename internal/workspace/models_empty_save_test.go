package workspace

import (
	"os"
	"path/filepath"
	"testing"
)

// An explicit models: [] is "no models". A save must keep the key: without it
// the reload reads every model of the user (ADR 0105).
func TestExplicitEmptyModelsSurvivesSave(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte("workspaces:\n  app:\n    directories: [/src/app]\n    models: []\n"), 0o600); err != nil {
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
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	c2, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if w := c2.Workspaces["app"]; !w.ModelsSet || len(w.Models) != 0 {
		t.Errorf("models: [] lost on save: ModelsSet=%v Models=%v", w.ModelsSet, w.Models)
	}
}
