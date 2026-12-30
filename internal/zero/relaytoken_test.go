package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/policy"
)

// relayGlab is ownerGlab plus the project lookup the mint needs.
func relayGlab(t *testing.T, list string, owned map[string]string) string {
	t.Helper()
	calls := ownerGlab(t, list, owned)
	dir := filepath.Dir(calls)
	sh := "#!/bin/sh\necho \"$*\" >> " + calls + "\ncase \"$*\" in\n" +
		"'api projects/grp%2Fproj'*) echo '{\"id\":7}';;\n" +
		"'api -X POST '*'/personal_access_tokens'*) echo '{\"id\":99,\"token\":\"glpat-new\",\"name\":\"n\",\"expires_at\":\"2099-01-01\"}';;\n" +
		"*paginate*) cat <<'J'\n" + list + "\nJ\n;;\n" +
		"'api /user '*) echo '{\"id\":1001}';;\n" +
		"'api -X DELETE '*) ;;\n" +
		"*) echo 'unexpected' >&2; exit 1;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(relayScript(sh, owned)), 0o755); err != nil {
		t.Fatal(err)
	}
	return calls
}

// relayScript adds the per-token GET answers before the catch-all of sh.
func relayScript(sh string, owned map[string]string) string {
	var pre string
	for id, body := range owned {
		pre += "'api /personal_access_tokens/" + id + " '*) cat <<'J'\n" + body + "\nJ\n;;\n"
	}
	return strings.Replace(sh, "case \"$*\" in\n", "case \"$*\" in\n"+pre, 1)
}

// relaySandbox is a sandbox with a GitLab forge on the host and the given
// forge tools. Its glab is the fake from ownerGlab (no GitLab is contacted).
func relaySandbox(t *testing.T, tools ...string) *Sandbox {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s := &Sandbox{Name: "z-aaaaaaaaaaaa", State: t.TempDir(), Tools: tools}
	s.write("forge", "gitlab", 0o600)
	s.write("forge.host", "gitlab.example.com", 0o600)
	s.write("forge.path", "grp/proj\n", 0o600)
	return s
}

// The forge server is added from the workspace's tools, with the forge's MCP
// endpoint, and only when there is a forge and tools (no user entry needed).
func TestForgeToolServerFromTools(t *testing.T) {
	s := relaySandbox(t, "get_project", "list_branches")
	srv, ok := s.forgeToolServer()
	if !ok || srv.Name != forgeServer || srv.URL != "https://gitlab.example.com/api/v4/mcp" {
		t.Fatalf("server = %+v, ok %v", srv, ok)
	}
	if strings.Join(srv.Tools, " ") != "get_project list_branches" {
		t.Errorf("tools %v", srv.Tools)
	}
	if err := core.CheckMCPServers([]core.MCPServer{srv}); err != nil {
		t.Errorf("the forge server must pass the same check as a user server: %v", err)
	}
	if _, ok := (&Sandbox{Name: "z-x", State: t.TempDir(), Tools: []string{"get_project"}}).forgeToolServer(); ok {
		t.Error("no forge: no server")
	}
	if _, ok := relaySandbox(t).forgeToolServer(); ok {
		t.Error("no tools: no server")
	}
}

// The forge server is part of the workspace policy, so approvePolicy sees it
// as a widening: a first grant, or a new tool, needs the user's yes.
func TestForgeToolServerIsAWidening(t *testing.T) {
	old := &policy.Policy{Capabilities: policy.DefaultCaps}
	one := relaySandbox(t, "get_project")
	srv, _ := one.forgeToolServer()
	newP := &policy.Policy{Capabilities: policy.DefaultCaps, MCPServers: []core.MCPServer{srv}}
	if w := policy.Widened(old, newP); len(w) == 0 {
		t.Fatalf("a new forge server must widen: %v", w)
	}
	two := relaySandbox(t, "get_project", "list_branches")
	srv2, _ := two.forgeToolServer()
	wider := &policy.Policy{Capabilities: policy.DefaultCaps, MCPServers: []core.MCPServer{srv2}}
	if w := policy.Widened(newP, wider); len(w) == 0 {
		t.Errorf("a new tool on the forge server must widen: %v", w)
	}
}

// up mints the token: the record holds the minted ID, the token file is 0600,
// and the secret reaches the relay only through mcpToken for the forge server.
func TestSyncRelayTokenMintsAndRecords(t *testing.T) {
	calls := relayGlab(t, "", nil)
	s := relaySandbox(t, "get_project")
	if err := s.syncRelayToken(); err != nil {
		t.Fatal(err)
	}
	if s.read("relay.id") == "" || s.read("relay.tools") != "get_project" || s.read("relay.url") != "https://gitlab.example.com/api/v4/mcp" {
		t.Errorf("record: id %q tools %q url %q", s.read("relay.id"), s.read("relay.tools"), s.read("relay.url"))
	}
	fi, err := os.Stat(s.path("relay.token"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("token file: %v %v", fi, err)
	}
	if b, _ := os.ReadFile(calls); !strings.Contains(string(b), "personal_access_tokens") {
		t.Errorf("no mint call: %q", b)
	}
}

// A workspace without forge tools revokes its relay token and forgets it.
func TestSyncRelayTokenRevokesWithoutTools(t *testing.T) {
	calls := relayGlab(t, "", map[string]string{"55": `{"id":55,"user_id":1001,"name":"z-aaaaaaaaaaaa/x","active":true,"revoked":false,"expires_at":"2099-01-01"}`})
	s := relaySandbox(t, "get_project")
	s.write("relay.id", "55", 0o600)
	s.write("relay.label", "z-aaaaaaaaaaaa/x", 0o600)
	s.write("relay.token", "glpat-secret", 0o600)
	s.write("relay.tools", "get_project", 0o600)
	s.write("relay.url", "https://gitlab.example.com/api/v4/mcp", 0o600)
	s.Tools = nil
	if err := s.syncRelayToken(); err != nil {
		t.Fatal(err)
	}
	if s.read("relay.id") != "" || s.read("relay.token") != "" {
		t.Errorf("state kept after revoke: id %q", s.read("relay.id"))
	}
	if got := deletes(calls); len(got) != 1 || got[0] != "55" {
		t.Errorf("revoked %v, want [55]", got)
	}
}

// pause and rm revoke the relay token through revokeRelayToken, which must
// refuse (and keep state) when the forge is not recorded.
func TestRevokeRelayTokenNeedsRecordedForge(t *testing.T) {
	s := relaySandbox(t, "get_project")
	s.write("relay.id", "55", 0o600)
	s.write("forge", "", 0o600)
	if err := s.revokeRelayToken(); err == nil || !strings.Contains(err.Error(), "not revoked") {
		t.Errorf("err = %v", err)
	}
	if s.read("relay.id") != "55" {
		t.Errorf("state dropped without a revoke: %q", s.read("relay.id"))
	}
}

// A renewal happens when the token is near its end: a token still valid for
// longer than renewBefore is kept (no mint, no revoke).
func TestSyncRelayTokenKeepsFreshToken(t *testing.T) {
	exp := time.Now().Add(5 * 24 * time.Hour).Format("2006-01-02")
	list := `[{"id":55,"user_id":1001,"name":"z-aaaaaaaaaaaa/x","expires_at":"` + exp + `"}]`
	calls := relayGlab(t, list, map[string]string{"55": `{"id":55,"user_id":1001,"name":"z-aaaaaaaaaaaa/x","active":true,"revoked":false,"expires_at":"` + exp + `"}`})
	s := relaySandbox(t, "get_project")
	s.write("relay.id", "55", 0o600)
	s.write("relay.label", "z-aaaaaaaaaaaa/x", 0o600)
	s.write("relay.token", "glpat-secret", 0o600)
	s.write("relay.tools", "get_project", 0o600)
	s.write("relay.url", "https://gitlab.example.com/api/v4/mcp", 0o600)
	if err := s.syncRelayToken(); err != nil {
		t.Fatal(err)
	}
	if s.read("relay.id") != "55" || s.read("relay.token") != "glpat-secret" {
		t.Errorf("fresh token replaced: id %q", s.read("relay.id"))
	}
	if b, _ := os.ReadFile(calls); strings.Contains(string(b), "-X POST") || len(deletes(calls)) != 0 {
		t.Errorf("unexpected mint or revoke: %q", b)
	}
}
