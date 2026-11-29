package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSystemUser(t *testing.T) {
	old := SystemUserFile
	defer func() { SystemUserFile = old }()
	SystemUserFile = filepath.Join(t.TempDir(), "user")

	if got := SystemUser(); got != "zero" {
		t.Errorf("no file: got %q, want zero", got)
	}
	if err := os.WriteFile(SystemUserFile, []byte("sandbox\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := SystemUser(); got != "sandbox" {
		t.Errorf("recorded name: got %q, want sandbox", got)
	}
	if err := os.WriteFile(SystemUserFile, []byte("\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := SystemUser(); got != "zero" {
		t.Errorf("empty file: got %q, want zero", got)
	}
}
