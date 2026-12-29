package zero

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/gate"
)

// TestMRLogStripsControlBytes: a title with an escape sequence and a BEL is
// written and read without them; the TUI prints what readMRs returns.
func TestMRLogStripsControlBytes(t *testing.T) {
	state := t.TempDir()
	evil := "\x1b]0;x\x07fix the thing\x1b[2J"
	if err := recordMR(state, mrRecord{Time: time.Now(), Project: "p", URL: "https://g.example/x\x1b", Title: evil}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(state, "mr.log"))
	if strings.ContainsAny(string(raw), "\x1b\x07") {
		t.Fatalf("control bytes written to mr.log: %q", raw)
	}
	// a line written by something else, with the bytes already in it
	f, _ := os.OpenFile(filepath.Join(state, "mr.log"), os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(time.Now().UTC().Format(time.RFC3339) + "\tp\thttps://g.example/y\t\x1b]0;x\x07bad\n")
	f.Close()
	for _, r := range readMRs(state) {
		if strings.ContainsAny(r.Title+r.URL+r.Project, "\x1b\x07") {
			t.Fatalf("control bytes read back: %q", r.Title)
		}
	}
}

// TestMRRecordRoundTrip: a merge request the gate opened is in the state
// after its URL, project and title; the line has four fields and no token.
func TestMRRecordRoundTrip(t *testing.T) {
	state := t.TempDir()
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	if err := recordMR(state, mrRecord{Time: at, Project: "group/project", URL: "https://gitlab.example.com/group/project/-/merge_requests/24", Title: "Fix\tthe\nbuild"}); err != nil {
		t.Fatal(err)
	}
	if err := recordMR(state, mrRecord{Time: at.Add(time.Minute), Project: "group/other", URL: "https://gitlab.example.com/group/other/-/merge_requests/3", Title: "two"}); err != nil {
		t.Fatal(err)
	}
	got := readMRs(state)
	if len(got) != 2 {
		t.Fatalf("records: %+v", got)
	}
	if got[0].URL != "https://gitlab.example.com/group/project/-/merge_requests/24" || got[0].Title != "Fix the build" || got[0].Project != "group/project" || !got[0].Time.Equal(at) {
		t.Errorf("first record: %+v", got[0])
	}
	raw, _ := os.ReadFile(filepath.Join(state, "mr.log"))
	if strings.Count(string(raw), "\n") != 2 || strings.Contains(string(raw), "glpat") || strings.Count(string(raw), "\t") != 6 {
		t.Errorf("mr.log not one line per MR with no secret:\n%s", raw)
	}
}

// TestMRRecordSkipsBadLines: a damaged line does not hide the good ones.
func TestMRRecordSkipsBadLines(t *testing.T) {
	state := t.TempDir()
	os.WriteFile(filepath.Join(state, "mr.log"), []byte("garbage\n2026-12-30T09:00:00Z\tg/p\thttps://gitlab.example.com/g/p/-/merge_requests/1\tok\n"), 0o600)
	if got := readMRs(state); len(got) != 1 || got[0].Title != "ok" {
		t.Errorf("records: %+v", got)
	}
}

// TestGateRecordsOpenedMR: the gate's success path records the merge request
// it opened, so the screen can show the link. Without the recording the
// state has no mr.log and this fails.
func TestGateRecordsOpenedMR(t *testing.T) {
	state := t.TempDir()
	gs := &gateSession{name: "zero-developer", state: state}
	old := openMRHook
	defer func() { openMRHook = old }()
	openMRHook = func(_ *gateSession, repo, ref string, m gate.MROptions) (string, error) {
		return "https://gitlab.example.com/group/developer/-/merge_requests/7", nil
	}
	ok := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}
	if err := gateMR(nil, gs, "report-status", "/group/developer.git", "refs/heads/zero/f1", gate.MROptions{Create: true, Title: "Add the feature"})(ok); err != nil {
		t.Fatal(err)
	}
	got := readMRs(state)
	if len(got) != 1 {
		t.Fatalf("no record after the gate opened a merge request: %+v", got)
	}
	if got[0].URL != "https://gitlab.example.com/group/developer/-/merge_requests/7" || got[0].Title != "Add the feature" || got[0].Project != "group/developer" {
		t.Errorf("record: %+v", got[0])
	}
}
