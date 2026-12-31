package zero

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Breee/z3r0/internal/workspace"
)

// A pulled LiteLLM skill is a host folder with SKILL.md: the existing skill
// path accepts it (no new delivery), and a workspace with directories: refuses
// it because it lies outside them (the same rule as any skill).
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
	if _, _, err := resolveGuidance(&workspace.Workspace{Skills: []string{skill}, Directories: []string{proj}}); err == nil {
		t.Fatal("a skill outside the workspace directories was accepted")
	}
}
