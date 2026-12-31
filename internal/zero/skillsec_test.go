package zero

import (
	"os"
	"path/filepath"
	"testing"
)

// A skill folder that holds a symlink to a file outside it is not copied:
// the scan skips the link and the outside file never reaches the sandbox (#565 review).
func TestSkillSymlinkOutsideNotCopied(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	skill := filepath.Join(home, ".local", "state", "zero", "skills", "litellm", "demo")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("PRIVATE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(skill, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	files, skip, err := scanInput(skill)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if f.rel == "notes.txt" {
			t.Fatal("a symlink to a file outside the skill folder is scheduled for copy")
		}
	}
	found := false
	for _, k := range skip {
		if k.rel == "notes.txt" && k.why == "symlink" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the symlink is not reported as skipped: %+v", skip)
	}
}

// A skill path that is swapped for a symlink to a folder outside the allowed
// roots after the config was read is refused when the copy is checked.
func TestSkillSwappedForSymlinkRefusedAtCopy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	skills := filepath.Join(home, ".local", "state", "zero", "skills", "litellm")
	skill := filepath.Join(skills, "demo")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	if err := checkSkillPaths([]string{skill}, []string{ws}); err != nil {
		t.Fatalf("config-time check refused a valid skill: %v", err)
	}
	// Swap after the config read.
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(skill); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, skill); err != nil {
		t.Fatal(err)
	}
	if err := checkSkillPaths([]string{skill}, []string{ws}); err == nil {
		t.Fatal("a skill swapped for a symlink out of the download folder was copied")
	}
}
