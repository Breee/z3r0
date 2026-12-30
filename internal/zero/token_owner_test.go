package zero

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/workspace"
)

// ownerGlab is a glab on PATH for the token tests: the signed-in user is
// 1001, list is the paginated token list, owned maps a token id to its GET
// answer. It logs every call.
func ownerGlab(t *testing.T, list string, owned map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	sh := "#!/bin/sh\necho \"$*\" >> " + calls + "\ncase \"$*\" in\n" +
		"*paginate*) cat <<'J'\n" + list + "\nJ\n;;\n" +
		"'api /user '*) echo '{\"id\":1001}';;\n" +
		"'api -X DELETE '*) ;;\n"
	for id, body := range owned {
		sh += "'api /personal_access_tokens/" + id + " '*) cat <<'J'\n" + body + "\nJ\n;;\n"
	}
	sh += "*) echo 'unexpected' >&2; exit 1;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return calls
}

func deletes(calls string) []string {
	b, _ := os.ReadFile(calls)
	var out []string
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 4 && f[1] == "-X" && f[2] == "DELETE" {
			out = append(out, strings.TrimPrefix(f[3], "/personal_access_tokens/"))
		}
	}
	return out
}

func TestTokenNames(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	suffix, err := labelSuffix()
	if err != nil {
		t.Fatal(err)
	}
	h, _ := os.Hostname()
	if !strings.HasPrefix(suffix, "@"+h+"/") || len(suffix) != len("@"+h+"/")+16 {
		t.Fatalf("suffix %q", suffix)
	}
	s := &Sandbox{Name: "z-0123456789ad", State: t.TempDir()}
	if got := s.label("forge"); got != "" {
		t.Errorf("no recorded name: %q, want none (never guessed)", got)
	}
	name, err := s.beginMint()
	if err != nil || !regexp.MustCompile(`^z-0123456789ad`+regexp.QuoteMeta(suffix)+`/[0-9a-f]{32}$`).MatchString(name) || s.read("forge.minting") != name {
		t.Fatalf("beginMint: %q, %v, marker %q", name, err, s.read("forge.minting"))
	}
	if again, _ := s.beginMint(); again == name {
		t.Errorf("two mints, one name: %q", name)
	}
	s.write("forge.minting", name, 0o600)
	if err := s.recordToken("77", name); err != nil {
		t.Fatal(err)
	}
	if s.label("forge") != name || s.read("forge.id") != "77" || s.read("forge.minting") != "" {
		t.Errorf("recorded: label %q id %q marker %q", s.label("forge"), s.read("forge.id"), s.read("forge.minting"))
	}
	if s.modelKeyAlias() != legacyLabel("z-0123456789ad") {
		t.Errorf("the model key alias changed: %q", s.modelKeyAlias())
	}
}

// sweepFakes puts glab (see ownerGlab) and an openshell on PATH whose
// gateway answers and knows no sandbox.
func sweepFakes(t *testing.T, list string, owned map[string]string) string {
	calls := ownerGlab(t, list, owned)
	sh := "#!/bin/sh\ncase \"$*\" in *'sandbox get'*) exit 1;; esac\nexit 0\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(calls), "openshell"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	return calls
}

// The orphan sweep revokes only tokens recorded on this machine by exact name
// and id whose sandbox is gone; a look-alike name is left to expire (ADR
// 0076, P39: another machine with the same hostname and machine id).
func TestOrphanSweepOnlyRecordedNames(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	suffix, err := labelSuffix()
	if err != nil {
		t.Fatal(err)
	}
	mine := "z-0123456789ab" + suffix + "/" + strings.Repeat("a", 32)
	twin := "z-0123456789ab" + suffix + "/" + strings.Repeat("b", 32) // same host and machine id, other nonce
	gone := &Sandbox{Name: "z-0123456789ab", State: filepath.Join(core.StateRoot(), "z-0123456789ab")}
	os.MkdirAll(gone.State, 0o700)
	gone.write("forge.id", "1", 0o600)
	gone.write("forge.label", mine, 0o600)
	gone.write("mcp.id", "7", 0o600)
	gone.write("mcp.label", "z-0123456789ab"+suffix+"/"+strings.Repeat("c", 32), 0o600)
	old := &Sandbox{Name: "z-0123456789ac", State: filepath.Join(core.StateRoot(), "z-0123456789ac")}
	os.MkdirAll(old.State, 0o700)
	old.write("forge.id", "6", 0o600) // recorded before ADR 0075: no label, old name

	tok := func(id, user int, name string) string {
		return fmt.Sprintf(`{"id":%d,"user_id":%d,"name":%q,"expires_at":"2099-01-01"}`, id, user, name)
	}
	list := "[" + strings.Join([]string{
		tok(1, 1001, mine), // recorded, sandbox gone: revoke
		tok(2, 1001, twin), // look-alike of another machine: keep
		tok(3, 1001, "z-0123456789af"+suffix+"/"+strings.Repeat("d", 32)), // recorded nowhere: keep
		tok(4, 2002, mine),                          // another user's: never
		tok(5, 1001, "z-0123456789ad/../../x@h/1"),  // not a workspace name: keep
		tok(6, 1001, legacyLabel("z-0123456789ac")), // recorded id, no recorded name: keep (ADR 0076)
		tok(7, 1001, mine),                          // recorded id, another name: keep
		tok(8, 1001, "cursor"),
	}, ",") + "]"
	calls := sweepFakes(t, list, map[string]string{
		"1": `{"user_id":1001,"name":"` + mine + `","active":true}`,
	})
	if err := revokeOrphans(gitlab.Forge{HostName: "gitlab.example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := deletes(calls); strings.Join(got, ",") != "1" {
		t.Fatalf("revoked %v, want 1 only", got)
	}
}

// A stopped mint is cleaned up by its exact name, and only if one token
// carries it.
func TestStoppedMintExactlyOne(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	name := "z-0123456789ad@h/0123456789abcdef/" + strings.Repeat("e", 32)
	tok := func(id int, name string) string {
		return fmt.Sprintf(`{"id":%d,"user_id":1001,"name":%q,"expires_at":"2099-01-01"}`, id, name)
	}
	s := &Sandbox{Name: "z-0123456789ad", State: t.TempDir()}
	s.write("forge.minting", name, 0o600)
	calls := ownerGlab(t, "["+tok(1, name)+","+tok(2, name)+"]", nil)
	if err := s.revokeUnrecorded(gitlab.Forge{HostName: "gitlab.example.com"}); err == nil || !strings.Contains(err.Error(), "revokes none") {
		t.Fatalf("two tokens with one name: %v", err)
	}
	if len(deletes(calls)) != 0 || s.read("forge.minting") != name {
		t.Fatalf("deleted %v, marker %q", deletes(calls), s.read("forge.minting"))
	}
	calls = ownerGlab(t, "["+tok(1, name)+","+tok(3, name+"0")+"]", map[string]string{"1": `{"user_id":1001,"name":"` + name + `","active":true}`})
	if err := s.revokeUnrecorded(gitlab.Forge{HostName: "gitlab.example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := deletes(calls); strings.Join(got, ",") != "1" || core.FileExists(s.path("forge.minting")) {
		t.Fatalf("revoked %v", got)
	}
}

// A revoke uses the name recorded with that token; a name GitLab does not
// confirm keeps the state, nothing is deleted.
func TestRevokeForgeUsesRecordedName(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s := &Sandbox{Name: "z-0123456789ad", State: t.TempDir()}
	s.write("forge", "gitlab", 0o600)
	s.write("forge.host", "gitlab.example.com", 0o600)
	s.write("forge.id", "77", 0o600)
	s.write("forge.label", "z-0123456789ad@h/0123456789abcdef", 0o600)

	calls := ownerGlab(t, "[]", map[string]string{"77": `{"user_id":1001,"name":"someone-else","active":true}`})
	if err := s.revokeForge(); err == nil || !strings.Contains(err.Error(), "zero did not revoke it") {
		t.Fatalf("mismatched name: %v", err)
	}
	if len(deletes(calls)) != 0 || s.read("forge.id") != "77" {
		t.Fatalf("deleted %v; state forge.id %q", deletes(calls), s.read("forge.id"))
	}
}

// zero ps lists recorded tokens, stopped mints and this machine's
// look-alikes (display only), and nothing else (ADR 0076).
func TestTokenLeftover(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	suffix, err := labelSuffix()
	if err != nil {
		t.Fatal(err)
	}
	n := func(sb, nonce string) string { return sb + suffix + "/" + strings.Repeat(nonce, 32) }
	rec := &Sandbox{Name: "z-0123456789ae", State: filepath.Join(core.StateRoot(), "z-0123456789ae")}
	os.MkdirAll(rec.State, 0o700)
	rec.write("forge.id", "1", 0o600)
	rec.write("forge.label", n("z-0123456789ae", "a"), 0o600)
	rec.write("forge.minting", n("z-0123456789ae", "b"), 0o600)
	exp := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		id, name, want string
	}{
		{"1", n("z-0123456789ae", "a"), "no workspace); to remove it: zero -w z-0123456789ae workspace rm"},
		{"2", n("z-0123456789ae", "b"), "stopped mint; the next zero up of z-0123456789ae revokes it)"},
		{"3", n("z-0123456789ae", "c"), "recorded nowhere on this machine; zero does not touch it, it expires on 2026-12-18)"},
		{"4", "z-0123456789ae@otherhost/0123456789abcdef/" + strings.Repeat("d", 32), ""},
		{"5", "z-0123456789ad/../../x" + suffix + "/" + strings.Repeat("e", 32), ""},
		{"6", "cursor", ""},
	} {
		why, ok := tokenLeftover(core.Token{ID: c.id, Name: c.name, Expires: exp}, suffix)
		if why != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q %v, want %q", c.id, why, ok, c.want)
		}
	}
}

// A workspace name is free text; its ID names everything technical, and a
// rename keeps the ID, the state and the sandbox (ADR 0077).
func TestWorkspaceIDAndRename(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	// the test serves its own socket: a runtime dir of its own, never the
	// user's, which a running zero-cp may hold
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	dir, err := core.RealPath(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	long := "argocd cluster apps (prod)"
	if err := Workspace(&out, long, []string{"create", dir}); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	s := sandboxOf(c, long)
	if !regexp.MustCompile(`^z-[0-9a-f]{12}$`).MatchString(s.Name) || s.Workspace != long || filepath.Base(s.State) != s.Name || len(s.Name) > 19 {
		t.Fatalf("sandbox %q workspace %q state %q", s.Name, s.Workspace, s.State)
	}
	os.MkdirAll(s.State, 0o700)
	s.write("forge.id", "5", 0o600)

	// the rename goes through zero-cp's socket (ADR 0096): serve it here
	sock, err := SocketPath()
	if err != nil {
		t.Fatal(err)
	}
	l, err := listenSock(sock)
	if err != nil {
		t.Fatal(err)
	}
	go apiServer(l)
	t.Cleanup(func() { l.Close() })
	if err := Workspace(&out, long, []string{"rename", "apps"}); err != nil {
		t.Fatal(err)
	}
	c, _ = loadConfig()
	if c.Workspaces[long] != nil || c.Workspaces["apps"] == nil {
		t.Fatalf("config after rename: %v", c.Workspaces)
	}
	if r := sandboxOf(c, "apps"); r.Name != s.Name || r.read("forge.id") != "5" {
		t.Fatalf("rename lost the ID or state: %q %q", r.Name, r.read("forge.id"))
	}

	// Renamed by hand in the config: refused with the command, then answered.
	b, _ := os.ReadFile(workspace.Path())
	os.WriteFile(workspace.Path(), []byte(strings.Replace(string(b), "apps:", "by hand:", 1)), 0o600)
	c, _ = loadConfig()
	if err := ensureID(c, "by hand", false); err == nil || !strings.Contains(err.Error(), `zero -w OLD workspace rename NEW "by hand"`) {
		t.Fatalf("hand rename: %v", err)
	}
	if err := Workspace(&out, "apps", []string{"rename", "by hand"}); err != nil {
		t.Fatalf("answer the hand rename: %v", err)
	}
	c, err = loadConfig()
	if err != nil || sandboxOf(c, "by hand").Name != s.Name {
		t.Fatalf("after the answer: %v", err)
	}
}
