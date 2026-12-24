package workspace

import (
	"slices"
	"strings"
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
	ok := []Config{
		{Workspaces: ws()},
		{Parts: Parts{Models: "litellm"}, Providers: []string{"github_copilot"}, Workspaces: ws()},
		{Parts: Parts{Models: "litellm"}, Providers: []string{"github_copilot"}, Workspaces: ws("github_copilot/*", "github_copilot/claude-haiku-4.5")},
	}
	for i, c := range ok {
		if err := c.CheckModels(); err != nil {
			t.Errorf("ok %d: %v", i, err)
		}
	}
	bad := map[string]Config{
		"unknown value":    {Parts: Parts{Models: "other"}},
		"unknown provider": {Parts: Parts{Models: "litellm"}, Providers: []string{"nope"}},
		"needs parts":      {Providers: []string{"github_copilot"}},
		"needs providers":  {Parts: Parts{Models: "litellm"}},
		"models needs":     {Workspaces: ws("github_copilot/*")},
		"want PROVIDER":    {Parts: Parts{Models: "litellm"}, Providers: []string{"github_copilot"}, Workspaces: ws("openai/gpt")},
		"not usable":       {Parts: Parts{Models: "litellm"}, Providers: []string{"github_copilot"}, Workspaces: ws("github_copilot/a b")},
		"listed twice":     {Parts: Parts{Models: "litellm"}, Providers: []string{"github_copilot"}, Workspaces: ws("github_copilot/*", "github_copilot/*")},
	}
	for want, c := range bad {
		if err := c.CheckModels(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
}
