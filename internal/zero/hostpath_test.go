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
