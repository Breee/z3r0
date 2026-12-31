package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestNeedsYouNoForgeNoRows: without a forge a saved merge request is not
// shown as open; the read is skipped, nothing is written.
func TestNeedsYouNoForgeNoRows(t *testing.T) {
	dir := t.TempDir()
	keep, warn := needsYou(dir, []mrRecord{{Time: time.Now(), Project: "g/p", URL: mrURL, Title: "t"}})
	if len(keep) != 0 || len(warn) != 0 {
		t.Fatalf("keep %v warn %v", keep, warn)
	}
}

// TestMRStatusLeavesNoTrace: the status read runs on the host. Its glab call
// and its answer are not written to the sandbox's state or logs (ADR 0103).
func TestMRStatusLeavesNoTrace(t *testing.T) {
	state := t.TempDir()
	bin := t.TempDir()
	sh := "#!/bin/sh\necho 'session-secret-value' >&2\necho '{\"state\":\"opened\",\"blocking_discussions_resolved\":true,\"detailed_merge_status\":\"mergeable\"}'\n"
	if err := os.WriteFile(filepath.Join(bin, "glab"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	s := &Sandbox{Name: "zero-x", State: state}
	s.write("forge", "gitlab", 0o600)
	s.write("forge.host", "gitlab.example.com", 0o600)
	keep, _ := needsYou(state, []mrRecord{{Time: time.Now(), Project: "g/p", URL: "https://gitlab.example.com/g/p/-/merge_requests/24", Title: "t"}})
	if len(keep) != 1 || keep[0].Need != "ready to merge" {
		t.Fatalf("keep = %+v", keep)
	}
	entries, _ := filepath.Glob(filepath.Join(state, "*"))
	for _, e := range entries {
		b, _ := os.ReadFile(e)
		if strings.Contains(string(b), "session-secret-value") {
			t.Errorf("glab output in sandbox state file %s", e)
		}
	}
}

// TestTUIDoesNotReadForge: the TUI only renders what the API answers; no file
// of the screen code calls glab or the forge package (ADR 0103 confirmation).
func TestTUIDoesNotReadForge(t *testing.T) {
	for _, f := range []string{"tui.go", "tuidetail.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"forge/gitlab", "glab", "needsYou(", "forgeOf("} {
			if strings.Contains(string(b), bad) {
				t.Errorf("%s uses %q; the TUI only renders the API's answer", f, bad)
			}
		}
	}
}
