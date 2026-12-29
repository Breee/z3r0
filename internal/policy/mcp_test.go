package policy

import (
	"fmt"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

func TestParseMCPServersRefusesBadEntries(t *testing.T) {
	bad := []string{
		"mcp_servers:\n  - name: gitlab\n    url: http://gitlab.example.com/api/v4/mcp\n    token_env: GL_TOKEN\n    tools: [get_project]\n",                                                                                                         // not https
		"mcp_servers:\n  - name: gitlab\n    url: https://u:p@gitlab.example.com/mcp\n    token_env: GL_TOKEN\n    tools: [get_project]\n",                                                                                                           // userinfo
		"mcp_servers:\n  - name: gitlab\n    url: https://gitlab.example.com/mcp?x=1\n    token_env: GL_TOKEN\n    tools: [get_project]\n",                                                                                                           // query
		"mcp_servers:\n  - name: GitLab_1\n    url: https://gitlab.example.com/mcp\n    token_env: GL_TOKEN\n    tools: [get_project]\n",                                                                                                             // name
		"mcp_servers:\n  - name: gitlab\n    url: https://gitlab.example.com/mcp\n    token_env: gl-token\n    tools: [get_project]\n",                                                                                                               // env name
		"mcp_servers:\n  - name: gitlab\n    url: https://gitlab.example.com/mcp\n    token_env: GL_TOKEN\n",                                                                                                                                         // no tools (fail closed)
		"mcp_servers:\n  - name: gitlab\n    url: https://gitlab.example.com/mcp\n    token_env: GL_TOKEN\n    tools: [\"a b\"]\n",                                                                                                                   // tool name
		"mcp_servers:\n  - name: gitlab\n    url: https://gitlab.example.com/mcp\n    token_env: GL_TOKEN\n    tools: [get_project]\n  - name: gitlab\n    url: https://gitlab.example.com/mcp\n    token_env: GL_TOKEN\n    tools: [get_project]\n", // dup
	}
	for i, b := range bad {
		if _, err := Parse([]byte(b)); err == nil {
			t.Errorf("case %d: accepted", i)
		}
	}
	good := "mcp_servers:\n  - name: gitlab\n    url: https://gitlab.example.com/api/v4/mcp\n    token_env: GITLAB_MCP_TOKEN\n    tools: [get_project]\n"
	if p, err := Parse([]byte(good)); err != nil || len(p.MCPServers) != 1 {
		t.Fatalf("good config refused: %v", err)
	}
}

// A new server or a new tool on a server is a widening (a question); removing
// one is not; a token_env change is shown as a change of the server.
func TestWidenedMCPServers(t *testing.T) {
	srv := func(tools ...string) core.MCPServer {
		return core.MCPServer{Name: "gitlab", URL: "https://gitlab.example.com/mcp", TokenEnv: "GL_TOKEN", Tools: tools}
	}
	pol := func(ss ...core.MCPServer) *Policy { return &Policy{MCPServers: ss} }
	old := pol(srv("get_project"))
	if w := Widened(old, pol(srv())); len(w) != 0 {
		t.Errorf("narrowing reported: %v", w)
	}
	if w := Widened(old, pol()); len(w) != 0 {
		t.Errorf("removing a server reported: %v", w)
	}
	if w := Widened(pol(), pol(srv("get_project"))); fmt.Sprint(w) != "[mcp gitlab https://gitlab.example.com/mcp]" {
		t.Errorf("new server = %v", w)
	}
	if w := Widened(old, pol(srv("get_project", "list_issues"))); fmt.Sprint(w) != "[mcp gitlab tool list_issues]" {
		t.Errorf("new tool = %v", w)
	}
	moved := srv("get_project")
	moved.TokenEnv = "OTHER_TOKEN"
	if w := Widened(old, pol(moved)); len(w) != 1 {
		t.Errorf("changed token_env not a question: %v", w)
	}
}
