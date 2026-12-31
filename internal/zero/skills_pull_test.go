package zero

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// A pulled LiteLLM skill is a host folder with SKILL.md: the existing skill
// path accepts it (no new delivery), also with directories: set, because the
// skill download folder is allowed outside them (ADR 0049, #565). A skill
// elsewhere on the host, outside the directories, is still refused.
func TestPulledSkillIsAWorkspaceSkill(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	dir := SkillsDir()
	skill := filepath.Join(dir, "pong-skill")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, skills, err := resolveGuidance(&workspace.Workspace{Skills: []string{skill}})
	if err != nil || len(skills) != 1 {
		t.Fatalf("pulled skill refused: %v %v", skills, err)
	}
	proj := t.TempDir()
	if _, _, err := resolveGuidance(&workspace.Workspace{Skills: []string{skill}, Directories: []string{proj}}); err != nil {
		t.Fatalf("pulled skill refused with directories: %v", err)
	}
	other := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := resolveGuidance(&workspace.Workspace{Skills: []string{other}, Directories: []string{proj}}); err == nil {
		t.Fatal("a skill outside the workspace directories was accepted")
	}
}
