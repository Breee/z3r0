package hostfiles

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProvider(t *testing.T) {
	root := t.TempDir()
	instruction := filepath.Join(root, "AGENTS.md")
	if err := os.WriteFile(instruction, []byte("guidance"), 0o600); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(root, "review")
	if err := os.Mkdir(skill, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("review"), 0o600); err != nil {
		t.Fatal(err)
	}
	provider := Provider{}
	if provider.Name() != "hostfiles" {
		t.Fatalf("name = %q", provider.Name())
	}
	files, err := provider.Instructions([]string{instruction})
	if err != nil || len(files) != 1 || files[0].Path != instruction {
		t.Fatalf("instructions = %v, %v", files, err)
	}
	dirs, err := provider.Skills([]string{skill})
	if err != nil || len(dirs) != 1 || dirs[0].Path != skill {
		t.Fatalf("skills = %v, %v", dirs, err)
	}
}

func TestProviderRejectsMissingReference(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := (Provider{}).Instructions([]string{missing}); err == nil {
		t.Fatal("missing instruction accepted")
	}
	if _, err := (Provider{}).Skills([]string{missing}); err == nil {
		t.Fatal("missing skill accepted")
	}
}
