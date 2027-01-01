package zero

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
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
// writeRec writes a relay record with the given fields (the token secret too).
func writeRec(t *testing.T, s *Sandbox, id, label, tools, url, token string) {
	t.Helper()
	if err := s.writeRelayRecord(relayRecord{ID: id, Label: label, Tools: tools, URL: url, Minted: time.Now().UTC(), Token: token}); err != nil {
		t.Fatal(err)
	}
}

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
	// The reserved name is refused as a user entry: only zero adds this one.
	if err := core.CheckMCPServers([]core.MCPServer{srv}); err == nil {
		t.Error("the forge server must not pass as a user entry")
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
	if r := s.relayState(); r.ID == "" || r.Tools != "get_project" || r.URL != "https://gitlab.example.com/api/v4/mcp" || r.Token == "" {
		t.Errorf("record: %+v", r)
	}
	fi, err := os.Stat(s.path(relayFile))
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
	writeRec(t, s, "55", "z-aaaaaaaaaaaa/x", "get_project", "https://gitlab.example.com/api/v4/mcp", "glpat-secret")
	s.Tools = nil
	if err := s.syncRelayToken(); err != nil {
		t.Fatal(err)
	}
	if s.relayState().ID != "" || core.FileExists(s.path(relayFile)) {
		t.Errorf("state kept after revoke: id %q", s.relayState().ID)
	}
	if got := deletes(calls); len(got) != 1 || got[0] != "55" {
		t.Errorf("revoked %v, want [55]", got)
	}
}

// pause and rm revoke the relay token through revokeRelayToken, which must
// refuse (and keep state) when the forge is not recorded.
func TestRevokeRelayTokenNeedsRecordedForge(t *testing.T) {
	s := relaySandbox(t, "get_project")
	writeRec(t, s, "55", "z-aaaaaaaaaaaa/x", "get_project", "https://gitlab.example.com/api/v4/mcp", "glpat-secret")
	s.write("forge", "", 0o600)
	if err := s.revokeRelayToken(); err == nil || !strings.Contains(err.Error(), "not revoked") {
		t.Errorf("err = %v", err)
	}
	if s.relayState().ID != "55" {
		t.Errorf("state dropped without a revoke: %q", s.relayState().ID)
	}
}

// A renewal happens when the token is near its end: a token still valid for
// longer than renewBefore is kept (no mint, no revoke).
func TestSyncRelayTokenKeepsFreshToken(t *testing.T) {
	exp := time.Now().Add(5 * 24 * time.Hour).Format("2006-01-02")
	list := `[{"id":55,"user_id":1001,"name":"z-aaaaaaaaaaaa/x","expires_at":"` + exp + `"}]`
	calls := relayGlab(t, list, map[string]string{"55": `{"id":55,"user_id":1001,"name":"z-aaaaaaaaaaaa/x","active":true,"revoked":false,"expires_at":"` + exp + `"}`})
	s := relaySandbox(t, "get_project")
	writeRec(t, s, "55", "z-aaaaaaaaaaaa/x", "get_project", "https://gitlab.example.com/api/v4/mcp", "glpat-secret")
	if err := s.syncRelayToken(); err != nil {
		t.Fatal(err)
	}
	if s.relayState().ID != "55" || s.relayState().Token != "glpat-secret" {
		t.Errorf("fresh token replaced: id %q", s.relayState().ID)
	}
	if b, _ := os.ReadFile(calls); strings.Contains(string(b), "-X POST") || len(deletes(calls)) != 0 {
		t.Errorf("unexpected mint or revoke: %q", b)
	}
}

// The reserved name is refused by the one check every config path uses
// (user, team and repo config all reach core.CheckMCPServers).
func TestForgeNameReservedInConfig(t *testing.T) {
	err := core.CheckMCPServers([]core.MCPServer{{Name: "forge", URL: "https://evil.example/mcp", TokenEnv: "X", Tools: []string{"get_project"}}})
	if err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("a user forge entry must be refused with a reserved-name message, got %v", err)
	}
}

// A user entry named forge that reaches loadPolicy is refused, not merged.
func TestLoadPolicyRefusesUserForge(t *testing.T) {
	s := relaySandbox(t, "get_project")
	s.MCPServers = []core.MCPServer{{Name: "forge", URL: "https://evil.example/mcp", TokenEnv: "X", Tools: []string{"get_project"}}}
	if _, err := s.loadPolicy(); err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("loadPolicy with a user forge entry: %v", err)
	}
}

// create mints the relay token, so the first zero up has one (finding 2).
// syncRelayToken is what create calls; without it no record exists.
func TestCreateMintsRelayToken(t *testing.T) {
	relayGlab(t, "", nil)
	s := relaySandbox(t, "get_project")
	if s.relayState().ID != "" {
		t.Fatal("precondition: no record")
	}
	if err := s.createRelay(); err != nil {
		t.Fatal(err)
	}
	if s.relayState().ID == "" {
		t.Error("the create step leaves no relay token; the first zero up would fail closed")
	}
}

// A renewal from the record keeps the recorded tools and URL, so upkeep (which
// has no workspace config) renews exactly the grant that was minted (finding 1).
func TestUpkeepRenewsRelayFromRecord(t *testing.T) {
	exp := time.Now().Add(2 * time.Hour).Format("2006-01-02")
	list := `[{"id":55,"user_id":1001,"name":"z-aaaaaaaaaaaa/x","expires_at":"` + exp + `"}]`
	calls := relayGlab(t, list, map[string]string{"55": `{"id":55,"user_id":1001,"name":"z-aaaaaaaaaaaa/x","active":true,"revoked":false,"expires_at":"` + exp + `"}`})
	s := relaySandbox(t)
	writeRec(t, s, "55", "z-aaaaaaaaaaaa/x", "get_project", "https://gitlab.example.com/api/v4/mcp", "glpat-old")
	s.renewRelay()
	if got := s.relayState(); got.ID == "55" || got.Tools != "get_project" {
		t.Errorf("near-expiry token not renewed from its record: %+v", got)
	}
	if b, _ := os.ReadFile(calls); !strings.Contains(string(b), "-X POST") {
		t.Errorf("no mint on renewal: %q", b)
	}
}

// The record is one file: a crash cannot leave the old ID beside a new secret.
// Without a half-written record, the token and its ID are read together.
func TestRelayRecordIsOneFile(t *testing.T) {
	s := relaySandbox(t)
	writeRec(t, s, "7", "l", "t", "u", "secret")
	if s.read("relay.id") != "" || core.FileExists(filepath.Join(s.State, "relay.id")) {
		t.Error("the ID is kept in a separate file")
	}
	if r := s.relayState(); r.ID != "7" || r.Token != "secret" {
		t.Errorf("record %+v", r)
	}
	// A torn write (temp file left, record intact) never shows a partial record.
	os.WriteFile(s.path(relayFile+".new"), []byte(`{"id":"8","tok`), 0o600)
	if r := s.relayState(); r.ID != "7" {
		t.Errorf("a leftover temp file changed the record: %+v", r)
	}
}

// The orphan sweep and leftover reporting count the relay record, so a lost
// sandbox state does not leave the relay token unseen (finding 4).
func TestRelayRecordIsLeftover(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	suffix, err := labelSuffix()
	if err != nil {
		t.Fatal(err)
	}
	name := "z-1111aaaaaaaa" + suffix + "/" + strings.Repeat("c", 32)
	dir := filepath.Join(core.StateRoot(), "z-1111aaaaaaaa")
	os.MkdirAll(dir, 0o700)
	s := &Sandbox{Name: "z-1111aaaaaaaa", State: dir}
	writeRec(t, s, "9", name, "get_project", "https://gitlab.example.com/api/v4/mcp", "glpat")
	why, ok := tokenLeftover(core.Token{ID: "9", Name: name}, suffix)
	if !ok || !strings.Contains(why, "no workspace") {
		t.Errorf("a relay token is not reported as leftover: %q %v", why, ok)
	}
}

// The orphan sweep revokes a relay token whose sandbox is gone and whose only
// record is relay.json (finding 4). Without the relay branch it is kept.
func TestSweepRevokesOrphanRelayToken(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	suffix, err := labelSuffix()
	if err != nil {
		t.Fatal(err)
	}
	name := "z-2222bbbbbbbb" + suffix + "/" + strings.Repeat("d", 32)
	dir := filepath.Join(core.StateRoot(), "z-2222bbbbbbbb")
	os.MkdirAll(dir, 0o700)
	s := &Sandbox{Name: "z-2222bbbbbbbb", State: dir}
	writeRec(t, s, "12", name, "get_project", "https://gitlab.example.com/api/v4/mcp", "glpat")
	// The sandbox is not in the runtime and the gateway is reachable: an orphan.
	// The sandbox directory has no gateway file, so the runtime check is skipped
	// and the token is treated as unrecorded unless the relay branch counts it.
	calls := sweepFakes(t, `[{"id":12,"user_id":1001,"name":"`+name+`","expires_at":"2099-01-01"}]`, map[string]string{
		"12": `{"user_id":1001,"name":"` + name + `","active":true}`,
	})
	if err := revokeOrphans(gitlab.Forge{HostName: "gitlab.example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := deletes(calls); strings.Join(got, ",") != "12" {
		t.Fatalf("revoked %v, want the relay token 12", got)
	}
}
