package gitlab

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMRNeeds: only open merge requests that need the user; a running
// pipeline and a merged or closed merge request never show.
func TestMRNeeds(t *testing.T) {
	pipe := func(s string) *struct {
		Status string `json:"status"`
	} {
		return &struct {
			Status string `json:"status"`
		}{s}
	}
	for _, c := range []struct {
		name string
		st   MRState
		want string
	}{
		{"conflicts", MRState{State: "opened", HasConflicts: true, BlockingDiscussionsResolved: true}, "conflicts"},
		{"failed pipeline", MRState{State: "opened", HeadPipeline: pipe("failed"), BlockingDiscussionsResolved: true}, "pipeline failed"},
		{"unresolved", MRState{State: "opened", BlockingDiscussionsResolved: false}, "unresolved comments"},
		{"ready", MRState{State: "opened", BlockingDiscussionsResolved: true, DetailedMergeStatus: "mergeable"}, "ready to merge"},
		{"running pipeline", MRState{State: "opened", HeadPipeline: pipe("running"), BlockingDiscussionsResolved: true, DetailedMergeStatus: "ci_still_running"}, ""},
		{"merged", MRState{State: "merged", DetailedMergeStatus: "mergeable", BlockingDiscussionsResolved: true}, ""},
		{"closed failed", MRState{State: "closed", HeadPipeline: pipe("failed"), BlockingDiscussionsResolved: true}, ""},
	} {
		if got := c.st.Needs(); got != c.want {
			t.Errorf("%s: Needs() = %q, want %q", c.name, got, c.want)
		}
	}
}

// TestMergeRequestIsAGet: the status read calls glab api with no method and no
// fields, so it can only read; the call goes to the signed-in host.
func TestMergeRequestIsAGet(t *testing.T) {
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	sh := "#!/bin/sh\necho \"$*\" >> " + calls + "\n" +
		"echo '{\"state\":\"opened\",\"blocking_discussions_resolved\":true,\"detailed_merge_status\":\"mergeable\"}'\n"
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	st, err := Forge{HostName: "gitlab.example.com"}.MergeRequest("group/app", "24")
	if err != nil {
		t.Fatal(err)
	}
	if st.Needs() != "ready to merge" {
		t.Fatalf("needs = %q", st.Needs())
	}
	b, _ := os.ReadFile(calls)
	got := strings.TrimSpace(string(b))
	want := "api projects/group%2Fapp/merge_requests/24 --hostname gitlab.example.com"
	if got != want {
		t.Fatalf("glab call = %q, want %q", got, want)
	}
}

// TestMergeRequestErrorHidesGlabOutput: a failing glab can print the host
// token; the error that reaches zero ps's warnings must not carry it, and
// must still say what to run.
func TestMergeRequestErrorHidesGlabOutput(t *testing.T) {
	dir := t.TempDir()
	const secret = "glpat-SECRET-do-not-leak"
	sh := "#!/bin/sh\necho 'token " + secret + " rejected (HTTP 401)' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	_, err := Forge{HostName: "gitlab.example.com"}.MergeRequest("group/app", "24")
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "token") {
		t.Fatalf("error leaks glab output: %q", err)
	}
	if !strings.Contains(err.Error(), "glab auth login --hostname gitlab.example.com") {
		t.Fatalf("error does not say how to fix it: %q", err)
	}
}
