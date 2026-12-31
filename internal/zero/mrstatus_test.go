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

// fakeGlab puts a glab stub first on PATH. Each call appends a line to calls
// (outside the sandbox state) and prints body on stdout, secret on stderr.
func fakeGlab(t *testing.T, body, secret string, calls string) {
	t.Helper()
	bin := t.TempDir()
	sh := "#!/bin/sh\necho call >> " + calls + "\necho '" + secret + "' >&2\necho '" + body + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "glab"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

func resetMRCache(t *testing.T, now func() time.Time) {
	t.Helper()
	mrStates.Lock()
	mrStates.m = map[string]mrStateEntry{}
	mrStates.now = now
	mrStates.Unlock()
	t.Cleanup(func() {
		mrStates.Lock()
		mrStates.m = map[string]mrStateEntry{}
		mrStates.now = time.Now
		mrStates.Unlock()
	})
}

func countCalls(t *testing.T, calls string) int {
	t.Helper()
	b, _ := os.ReadFile(calls)
	return strings.Count(string(b), "call")
}

const readyBody = `{"state":"opened","blocking_discussions_resolved":true,"detailed_merge_status":"mergeable"}`

func forgeState(t *testing.T) string {
	t.Helper()
	state := t.TempDir()
	s := &Sandbox{Name: "zero-x", State: state}
	s.write("forge", "gitlab", 0o600)
	s.write("forge.host", "gitlab.example.com", 0o600)
	return state
}

var testMR = mrRecord{Time: time.Now(), Project: "g/p", URL: "https://gitlab.example.com/g/p/-/merge_requests/24", Title: "t"}

// TestNeedsYouCachesReads: two refreshes within the TTL cost one GET; after
// the TTL the merge request is read again.
func TestNeedsYouCachesReads(t *testing.T) {
	now := time.Unix(1000, 0)
	resetMRCache(t, func() time.Time { return now })
	calls := filepath.Join(t.TempDir(), "calls")
	fakeGlab(t, readyBody, "s", calls)
	state := forgeState(t)
	for i := 0; i < 2; i++ {
		if keep, _ := needsYou(state, []mrRecord{testMR}); len(keep) != 1 {
			t.Fatalf("refresh %d: keep = %+v", i, keep)
		}
	}
	if n := countCalls(t, calls); n != 1 {
		t.Fatalf("two refreshes within TTL: %d glab calls, want 1", n)
	}
	now = now.Add(mrStateTTL + time.Second)
	needsYou(state, []mrRecord{testMR})
	if n := countCalls(t, calls); n != 2 {
		t.Fatalf("after TTL: %d glab calls, want 2", n)
	}
}

// TestNeedsYouDoesNotCacheErrors: a failed read is retried on the next refresh.
func TestNeedsYouDoesNotCacheErrors(t *testing.T) {
	resetMRCache(t, time.Now)
	bin := t.TempDir()
	calls := filepath.Join(t.TempDir(), "calls")
	flag := filepath.Join(t.TempDir(), "ok")
	sh := "#!/bin/sh\necho call >> " + calls + "\nif [ ! -f " + flag + " ]; then echo 'boom' >&2; exit 1; fi\necho '" + readyBody + "'\n"
	os.WriteFile(filepath.Join(bin, "glab"), []byte(sh), 0o755)
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	state := forgeState(t)
	if _, warn := needsYou(state, []mrRecord{testMR}); len(warn) != 1 {
		t.Fatalf("first refresh warn = %v, want one", warn)
	}
	os.WriteFile(flag, nil, 0o600)
	if keep, warn := needsYou(state, []mrRecord{testMR}); len(keep) != 1 || len(warn) != 0 {
		t.Fatalf("retry: keep %v warn %v", keep, warn)
	}
}

// TestNeedsYouRefusesProjectMismatch: the record's project must be the URL's
// project on the forge host; otherwise no GET is made at all.
func TestNeedsYouRefusesProjectMismatch(t *testing.T) {
	resetMRCache(t, time.Now)
	calls := filepath.Join(t.TempDir(), "calls")
	fakeGlab(t, readyBody, "s", calls)
	state := forgeState(t)
	bad := []mrRecord{
		{Project: "other/p", URL: "https://gitlab.example.com/g/p/-/merge_requests/24"},
		{Project: "g/p", URL: "https://evil.example.org/g/p/-/merge_requests/24"},
		{Project: "g/p", URL: "https://gitlab.example.com/g/p/-/merge_requests/24x"},
		{Project: "g/p", URL: "https://gitlab.example.com/g/p/-/merge_requests/+5"},
		{Project: "g/p", URL: "https://gitlab.example.com/g/p/-/merge_requests/"},
		{Project: "g/p", URL: "https://gitlab.example.com/g/p/-/merge_requests/24"}, // the only valid one
	}
	keep, warn := needsYou(state, bad)
	if n := countCalls(t, calls); n != 1 {
		t.Fatalf("glab calls = %d, want 1 (only the matching record)", n)
	}
	if len(warn) != 5 || len(keep) != 1 {
		t.Fatalf("keep %d warn %d: %v", len(keep), len(warn), warn)
	}
}

// TestNeedsYouLeaksNothing: the glab answer and its stderr reach neither the
// warnings nor any file under HOME (the sandbox state and the logs live there).
func TestNeedsYouLeaksNothing(t *testing.T) {
	resetMRCache(t, time.Now)
	home := t.TempDir()
	t.Setenv("HOME", home)
	const secret = "session-secret-value"
	calls := filepath.Join(t.TempDir(), "calls")
	fakeGlab(t, readyBody, secret, calls)
	state := forgeState(t)
	keep, warn := needsYou(state, []mrRecord{testMR})
	if len(keep) != 1 {
		t.Fatalf("keep = %+v", keep)
	}
	for _, w := range warn {
		if strings.Contains(w, secret) {
			t.Errorf("secret in warning %q", w)
		}
	}
	filepath.Walk(home, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), secret) {
				t.Errorf("glab output in %s", p)
			}
		}
		return nil
	})
}
