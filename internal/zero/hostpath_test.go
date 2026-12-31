package zero

import (
	"os"
	"path/filepath"
	"testing"
)

// A team-sourced instruction or skill that names a secret file (ssh key,
// .env, .netrc) is refused before it is copied into the sandbox.
func TestInstructionSecretNameRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	key := filepath.Join(home, "id_ed25519")
	if err := os.WriteFile(key, []byte("PRIVATE"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkGuidancePaths([]string{"~/id_ed25519"}, nil); err == nil {
		t.Fatal("a secret-named instruction reached the sandbox")
	}
}

// A symlink from an instruction to a host file outside the team repo is
// refused: the copy would carry a file the user never named (ADR 0039).
func TestInstructionSymlinkEscapeRefused(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	secret := filepath.Join(t.TempDir(), "passwd-like")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(home, "notes.md")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir() // the workspace directory: the instruction must stay in it
	if err := checkGuidancePaths([]string{"~/notes.md"}, []string{ws}); err == nil {
		t.Fatal("a symlink escape reached the sandbox")
	}
}

// A pulled LiteLLM skill under zero's skill download folder is accepted
// outside the workspace directories (ADR 0049, #565).
func TestSkillInSkillsDownloadAccepted(t *testing.T) {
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
	ws := t.TempDir()
	if err := checkSkillPaths([]string{"~/.local/state/zero/skills/litellm/demo"}, []string{ws}); err != nil {
		t.Fatalf("a pulled skill was refused: %v", err)
	}
}

// Only the skill download folder is allowed outside the workspace: another
// folder under the state folder, and a symlink in the download folder that
// points elsewhere, are refused.
func TestSkillsDownloadOnlyThatFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_STATE_HOME", "")
	state := filepath.Join(home, ".local", "state", "zero")
	other := filepath.Join(state, "identity")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "notes.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	skills := filepath.Join(state, "skills")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(skills, "escape")); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	if err := checkSkillPaths([]string{"~/.local/state/zero/identity/notes.md"}, []string{ws}); err == nil {
		t.Fatal("a file outside the download folder reached the sandbox")
	}
	if err := checkSkillPaths([]string{"~/.local/state/zero/skills/escape"}, []string{ws}); err == nil {
		t.Fatal("a symlink out of the download folder reached the sandbox")
	}
	// Instructions are not allowed from the download folder.
	if err := os.WriteFile(filepath.Join(skills, "notes.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := checkGuidancePaths([]string{"~/.local/state/zero/skills/notes.md"}, []string{ws}); err == nil {
		t.Fatal("an instruction from the skill download folder was accepted")
	}
}
