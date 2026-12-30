package litellmauth

import "testing"

// A sign-in written to the plain-text file must be found by Resolve, so
// status and the model path read what login wrote (found in a live test on a disposable VM).
func TestResolveFollowsPlaintextFile(t *testing.T) {
	dir := t.TempDir()
	ep := "https://llm.example.com"
	if got := Resolve(dir, ep); got != Keyring {
		t.Fatalf("no file: got %v, want keyring", got)
	}
	if err := Save(File, dir, Session{Endpoint: ep, RefreshToken: "t"}); err != nil {
		t.Fatal(err)
	}
	if got := Resolve(dir, ep); got != File {
		t.Fatalf("file written: got %v, want file", got)
	}
}
