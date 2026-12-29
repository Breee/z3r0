package zero

import (
	"os/exec"
	"strings"
	"testing"
	"time"
)

// save fails before writing: the load must not hang and the error names save.
func TestPipeImageSaveFailsEarly(t *testing.T) {
	done := make(chan error, 1)
	go func() {
		done <- pipeImage(exec.Command("sh", "-c", "echo nope >&2; exit 4"),
			exec.Command("sh", "-c", "cat >/dev/null"), "localhost/x")
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "save") {
			t.Fatalf("err = %v, want a save error", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("hang when save fails early")
	}
}

// load succeeds, save exits nonzero: must report save.
func TestPipeImageSaveFailsAfterLoad(t *testing.T) {
	err := pipeImage(exec.Command("sh", "-c", "echo x; exit 5"),
		exec.Command("sh", "-c", "cat >/dev/null"), "localhost/x")
	if err == nil || !strings.Contains(err.Error(), "save") {
		t.Fatalf("err = %v, want a save error", err)
	}
}

// happy path: both succeed.
func TestPipeImageHappy(t *testing.T) {
	if err := pipeImage(exec.Command("sh", "-c", "echo x"),
		exec.Command("sh", "-c", "cat >/dev/null"), "localhost/x"); err != nil {
		t.Fatalf("happy path: %v", err)
	}
}
