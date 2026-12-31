package gitlab

import (
	"encoding/json"
	"fmt"
	"net/url"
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
	out, err := g.glab("api", "projects/"+url.PathEscape(project)+"/merge_requests/"+url.PathEscape(iid))
	if err != nil {
		return MRState{}, fmt.Errorf("merge request %s: %w", iid, err)
	}
	var st MRState
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		return MRState{}, fmt.Errorf("merge request %s: bad response", iid)
	}
	return st, nil
}
