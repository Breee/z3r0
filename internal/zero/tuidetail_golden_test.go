package zero

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestDetailScreenFromAPI renders the Overview and Access tabs of a workspace
// from the structured fields of the API (WorkspaceRow), and compares them with
// testdata/detail_access.golden. Set UPDATE_GOLDEN=1 to rewrite it. The screen
// reads no state: every line comes from the answer.
func TestDetailScreenFromAPI(t *testing.T) {
	ov := &Overview{Workspaces: []WorkspaceRow{{
		ID: "z-0123456789ab", Name: "developer", Status: "running", Tool: "podman",
		Access: "gitlab 5d", Rules: "ok", Directories: 2,
		Dirs:        []string{"/home/demo/projects/example-app", "/home/demo/projects/example-lib"},
		Policy:      PolicyOf{Capabilities: []string{"git.read"}, Allow: []string{"registry.example.com:443"}},
		GitLabHost:  "gitlab.example.com",
		Projects:    []string{"group/developer", "group/developer2"},
		Permissions: []string{"git.read", "git.push"},
		Identity:    "abc123",
		Grant:       true,
		Agent:       "http://127.0.0.1:4096",
	}}}
	o, _, _, err := overviewFrom(ov)
	if err != nil {
		t.Fatal(err)
	}
	m := home{w: 120, h: 60, rows: o.rows, info: infoOf(o.rows), ws: o.c.Workspaces}
	m.dname = "developer"
	m.tab = tabAccess
	colour := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	got := colour.ReplaceAllString(strings.Join(m.accessLines(m.detailRow()), "\n")+"\n--- overview\n"+
		strings.Join(m.overviewLines(m.detailRow()), "\n")+"\n", "")
	const golden = "testdata/detail_access.golden"
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("detail screen differs from %s\n--- got\n%s", golden, got)
	}
}
