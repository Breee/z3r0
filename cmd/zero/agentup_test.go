package main

import (
	"slices"
	"testing"
)

// Item 1 (CLI side): each agent command is brought up through the API (apiUpFirst)
// before its step, so the first run and a widened policy are asked as zero up
// asks them. A command missing from agentCommands would attach without the
// question; this test lists the commands dispatch runs and fails on any gap.
func TestAgentCommandsGoThroughAPIUp(t *testing.T) {
	for _, c := range []string{"opencode", "web", "vscode", "copilot", "claude", "run"} {
		if !slices.Contains(agentCommands, c) {
			t.Errorf("agent command %s is not in agentCommands: it would run without the API's up and question", c)
		}
	}
	for _, c := range agentCommands {
		if slices.Contains(apiCommands, c) {
			t.Errorf("%s is both an API operation and an agent command", c)
		}
	}
}

// upNext names the workspace when -w was given (item 9).
func TestUpNextNamesWorkspace(t *testing.T) {
	old := workspaceName
	defer func() { workspaceName = old }()
	workspaceName = "api"
	if got := upNext("api"); got != "opencode -w api" {
		t.Errorf("with -w: %q", got)
	}
}
