package gitlab

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
)

// MRState is the part of a merge request the status read needs (GET
// /projects/:id/merge_requests/:iid). The read is a GET through the host's
// glab session; nothing is written (ADR 0103).
type MRState struct {
	State                       string `json:"state"`
	HasConflicts                bool   `json:"has_conflicts"`
	BlockingDiscussionsResolved bool   `json:"blocking_discussions_resolved"`
	DetailedMergeStatus         string `json:"detailed_merge_status"`
	HeadPipeline                *struct {
		Status string `json:"status"`
	} `json:"head_pipeline"`
}

// Needs is why an open merge request needs the user, or "" when it does not.
// Only open merge requests count; a running pipeline does not.
func (s MRState) Needs() string {
	if s.State != "opened" {
		return ""
	}
	switch {
	case s.HasConflicts || s.DetailedMergeStatus == "conflict":
		return "conflicts"
	case s.HeadPipeline != nil && s.HeadPipeline.Status == "failed":
		return "pipeline failed"
	case !s.BlockingDiscussionsResolved:
		return "unresolved comments"
	case s.DetailedMergeStatus == "mergeable":
		return "ready to merge"
	}
	return ""
}

// MergeRequest reads the state of one merge request of project by its iid.
func (g Forge) MergeRequest(project, iid string) (MRState, error) {
	out, err := g.glabQuiet("api", "projects/"+url.PathEscape(project)+"/merge_requests/"+url.PathEscape(iid))
	if err != nil {
		return MRState{}, fmt.Errorf("merge request %s: %w", iid, err)
	}
	var st MRState
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		return MRState{}, fmt.Errorf("merge request %s: bad response", iid)
	}
	return st, nil
}

var httpCode = regexp.MustCompile(`\(HTTP ([0-9]{3})\)`)

// glabQuiet runs glab like Forge.glab, but keeps glab's stderr out of the
// error: it can echo the token. The error names the HTTP status (when glab
// gives one) and the command that fixes it, never glab's output.
func (g Forge) glabQuiet(args ...string) (string, error) {
	cmd := exec.Command("glab", append(args, "--hostname", g.HostName)...)
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	if err := cmd.Run(); err != nil {
		if m := httpCode.FindStringSubmatch(errBuf.String()); m != nil {
			if m[1] == "401" {
				return "", fmt.Errorf("glab is not signed in to %s (HTTP 401); run: glab auth login --hostname %s", g.HostName, g.HostName)
			}
			return "", fmt.Errorf("glab got HTTP %s from %s; check: glab auth status --hostname %s", m[1], g.HostName, g.HostName)
		}
		return "", fmt.Errorf("glab failed on %s; check: glab auth status --hostname %s", g.HostName, g.HostName)
	}
	return strings.TrimRight(out.String(), "\n"), nil
}
