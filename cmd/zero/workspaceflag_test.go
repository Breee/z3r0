package main

import (
	"slices"
	"testing"
)

// -w before the prompt of run, or before the args of copilot and claude, names
// the workspace; the prompt keeps every other word (issue #543 item 5).
func TestWorkspaceFlagBeforeRawVerbArgs(t *testing.T) {
	for _, tc := range []struct {
		cmd  string
		in   []string
		ws   string
		rest []string
	}{
		{"run", []string{"-w", "app", "answer x"}, "app", []string{"answer x"}},
		{"run", []string{"--workspace=app", "explain", "-w", "other"}, "app", []string{"explain", "-w", "other"}},
		{"copilot", []string{"-w", "app", "-p", "x"}, "app", []string{"-p", "x"}},
		{"claude", []string{"--workspace", "app", "--model", "m"}, "app", []string{"--model", "m"}},
		{"run", []string{"explain", "-w", "app"}, "", []string{"explain", "-w", "app"}},
	} {
		ws, rest, ok := workspaceFlag(tc.cmd, tc.in)
		if tc.ws == "" {
			if ok {
				t.Errorf("%s %v: got workspace %q, want none", tc.cmd, tc.in, ws)
			}
		} else if !ok || ws != tc.ws {
			t.Errorf("%s %v: workspace %q ok=%v, want %q", tc.cmd, tc.in, ws, ok, tc.ws)
		}
		if !slices.Equal(rest, tc.rest) {
			t.Errorf("%s %v: rest %v, want %v", tc.cmd, tc.in, rest, tc.rest)
		}
	}
}
