package zero

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// mrRecord is one merge request the gate opened for a sandbox. The state
// keeps the URL, project and title only; no token, no diff (#392).
type mrRecord struct {
	Time    time.Time
	Project string
	URL     string
	Title   string
	Need    string // why an open merge request needs the user; "" in mr.log (ADR 0103)
}

// recordMR appends a merge request to the sandbox's mr.log, one tab-separated
// line each: time, project, URL, title. Titles with tabs or newlines are
// flattened so each record stays one line.
func recordMR(state string, r mrRecord) error {
	// control bytes (ESC, BEL, C1) go too: the title comes from sandbox text
	// and the TUI prints it (#402 review)
	clean := func(s string) string {
		return strings.Join(strings.Fields(strings.ReplaceAll(core.Clean(s), "\t", " ")), " ")
	}
	line := fmt.Sprintf("%s\t%s\t%s\t%s\n", r.Time.UTC().Format(time.RFC3339), clean(r.Project), clean(r.URL), clean(r.Title))
	f, err := os.OpenFile(filepath.Join(state, "mr.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(line)
	return err
}

// readMRs returns the merge requests of a sandbox, oldest first. A line that
// does not parse is skipped.
func readMRs(state string) []mrRecord {
	b, err := os.ReadFile(filepath.Join(state, "mr.log"))
	if err != nil {
		return nil
	}
	var out []mrRecord
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		p := strings.Split(l, "\t")
		if len(p) != 4 {
			continue
		}
		t, err := time.Parse(time.RFC3339, p[0])
		if err != nil {
			continue
		}
		out = append(out, mrRecord{Time: t, Project: core.Clean(p[1]), URL: core.Clean(p[2]), Title: core.Clean(p[3])})
	}
	return out
}
