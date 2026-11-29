package workspace

import (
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

func TestResolveContext(t *testing.T) {
	c := &Config{Current: "team", Workspaces: map[string]*Workspace{
		"api":    {Directories: []string{"/src/api"}},
		"team":   {Directories: []string{"/src/web", "/src/shared"}},
		"hotfix": {Directories: []string{"/src/shared"}},
		"other":  {Directories: []string{"/src/api2"}},
	}}
	cases := []struct{ flag, env, cwd, name, source string }{
		{"api", "team", "/src/web", "api", "flag"},
		{"", "hotfix", "/src/api", "hotfix", "env"},
		{"", "", "/src/api/cmd", "api", "cwd"},
		{"", "", "/src/api2", "other", "cwd"},
		{"", "", "/src/shared", "team", "current"},
		{"", "", "/elsewhere", "team", "current"},
	}
	for _, tc := range cases {
		name, source, err := c.Resolve(tc.flag, tc.env, tc.cwd)
		if err != nil || name != tc.name || source != tc.source {
			t.Errorf("resolve(%q,%q,%q) = %q %q %v, want %q %q", tc.flag, tc.env, tc.cwd, name, source, err, tc.name, tc.source)
		}
	}
	if _, _, err := c.Resolve("nope", "", "/src/api"); err == nil {
		t.Error("unknown -c accepted")
	}
	c.Current = "api"
	if _, _, err := c.Resolve("", "", "/src/shared"); err == nil || !strings.Contains(err.Error(), "hotfix, team") {
		t.Errorf("ambiguous cwd: %v", err)
	}
	c.Current = ""
	if name, _, err := c.Resolve("", "", "/elsewhere"); name != "" || err != nil {
		t.Errorf("no context: %q %v", name, err)
	}
	for in, want := range map[string]string{"developer": "developer", "My_Repo.go": "my-repo-go", "---": ""} {
		if got := Name(in); got != want {
			t.Errorf("wsName(%q) = %q, want %q", in, got, want)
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
