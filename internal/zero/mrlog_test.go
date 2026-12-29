package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
