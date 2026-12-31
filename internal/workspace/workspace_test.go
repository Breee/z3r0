package workspace

import (
	"slices"
	"testing"
)

func TestSandboxName(t *testing.T) {
	cases := map[string]string{
		"myrepo":     "zero-myrepo",
		"My.Repo":    "zero-my-repo",
		"Z3R0":       "zero-z3r0",
		"foo_bar":    "zero-foo-bar",
		"UPPER CASE": "zero-upper-case",
	}
	for in, want := range cases {
		if got := SandboxName(in); got != want {
			t.Errorf("SandboxName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAtListsHoldingWorkspaces(t *testing.T) {
	c := &Config{Workspaces: map[string]*Workspace{
		"api":    {Directories: []string{"/src/api"}},
		"team":   {Directories: []string{"/src/web", "/src/shared"}},
		"hotfix": {Directories: []string{"/src/shared"}},
	}}
	cases := map[string][]string{
		"/src/api/cmd": {"api"},
		"/src/shared":  {"hotfix", "team"},
		"/src/web2":    nil,
		"/elsewhere":   nil,
	}
	for dir, want := range cases {
		if got := c.At(dir); !slices.Equal(got, want) {
			t.Errorf("At(%q) = %v, want %v", dir, got, want)
		}
	}
}

func TestCheckModels(t *testing.T) {
	ws := func(m ...string) map[string]*Workspace {
		return map[string]*Workspace{"a": {Directories: []string{"/x"}, Models: m}}
	}
	const llm = "https://llm.example.com"
	// exact names as the proxy lists them, never a provider prefix (ADR 0105)
	ok := []Config{
		{Workspaces: ws()},
		{LiteLLM: llm, Workspaces: ws("ollama/llama3.2:3b", "economy", "balanced")},
		{LiteLLM: llm, Workspaces: ws("github_copilot/claude-haiku-4.5")},
	}
	for i, c := range ok {
		if err := c.CheckModels(); err != nil {
			t.Errorf("ok %d: %v", i, err)
		}
	}
	bad := map[string]Config{
		"models needs litellm": {Workspaces: ws("economy")},
		"wildcard":             {LiteLLM: llm, Workspaces: ws("ollama/*")},
		"grant as a name":      {LiteLLM: llm, Workspaces: ws("all-proxy-models")},
		"all-team-models":      {LiteLLM: llm, Workspaces: ws("all-team-models")},
		"no-default-models":    {LiteLLM: llm, Workspaces: ws("no-default-models")},
		"not usable":           {LiteLLM: llm, Workspaces: ws("economy a")},
		"ollama/":              {LiteLLM: llm, Workspaces: ws("ollama/")},
		"listed twice":         {LiteLLM: llm, Workspaces: ws("economy", "economy")},
	}
	for want, c := range bad {
		if err := c.CheckModels(); err == nil {
			t.Errorf("%s: accepted", want)
		}
	}
}
