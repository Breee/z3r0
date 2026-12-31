package litellmauth

import (
	"testing"
)

// Current reads the one stored sign-in from the plain-text store; nothing and
// two stored sign-ins are errors that name the fix.
func TestCurrentFromFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := Current(dir); err == nil {
		t.Fatal("nothing stored: want an error")
	}
	if err := Save(File, dir, Session{Endpoint: "https://llm.example.com", RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	ep, err := Current(dir)
	if err != nil || ep != "https://llm.example.com" {
		t.Fatalf("Current = %q, %v", ep, err)
	}
	if err := Save(File, dir, Session{Endpoint: "https://other.example.com", RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
	if _, err := Current(dir); err == nil {
		t.Fatal("two sign-ins: want an error")
	}
}
