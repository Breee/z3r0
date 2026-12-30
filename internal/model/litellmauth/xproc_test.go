package litellmauth

import (
	"context"
	"testing"
	"time"
)

// Finding 3: a refresh in another process holds the same lock. Here a second
// holder of the file lock stands for that process; the refresh must wait.
func TestRefreshWaitsForTheCrossProcessLock(t *testing.T) {
	srv, rot := fakeLiteLLM(t)
	dir := t.TempDir()
	c, _ := New(srv.URL)
	if err := Save(File, dir, Session{Endpoint: c.Base, ClientID: "cid", RefreshToken: "r0"}); err != nil {
		t.Fatal(err)
	}
	unlock, err := lockFile(dir, c.Base)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := (&Refresher{C: c, Storage: File, Dir: dir}).Access(context.Background())
		done <- err
	}()
	select {
	case <-done:
		t.Fatal("refresh ran while another process held the lock")
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if *rot != 1 {
		t.Fatalf("%d rotations, want 1", *rot)
	}
}
