package zero

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/forge/gitlab"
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
	s := &Sandbox{Name: "zero-x", State: t.TempDir()}
	if got := s.label("forge"); got != legacyLabel("zero-x") {
		t.Errorf("no recorded name: %q, want the old one", got)
	}
	name, err := s.beginMint()
	if err != nil || name != "zero-x"+suffix || s.read("forge.minting") != name {
		t.Fatalf("beginMint: %q, %v, marker %q", name, err, s.read("forge.minting"))
	}
	if err := s.recordToken("77", name); err != nil {
		t.Fatal(err)
	}
	if s.label("forge") != name || s.read("forge.id") != "77" || s.read("forge.minting") != "" {
		t.Errorf("recorded: label %q id %q marker %q", s.label("forge"), s.read("forge.id"), s.read("forge.minting"))
	}
	if s.modelKeyAlias() != legacyLabel("zero-x") {
		t.Errorf("the model key alias changed: %q", s.modelKeyAlias())
	}
}

// The orphan sweep revokes only this machine's orphans of the signed-in user
// (ADR 0075).
func TestOrphanSweepOnlyThisMachine(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	suffix, err := labelSuffix()
	if err != nil {
		t.Fatal(err)
	}
	h, _ := os.Hostname()
	mine := "zero-gone" + suffix
	tok := func(id, user int, name string) string {
		return fmt.Sprintf(`{"id":%d,"user_id":%d,"name":%q,"expires_at":"2099-01-01"}`, id, user, name)
	}
	list := "[" + strings.Join([]string{
		tok(1, 1001, mine), // this machine's orphan: revoke
		tok(2, 1001, "zero-gone@"+h+"/ffffffffffffffff"), // same host name, other machine
		tok(3, 1001, legacyLabel("zero-gone")),           // old name: expires on its own
		tok(4, 2002, mine),                               // another user's
		tok(5, 1001, "cursor"),
	}, ",") + "]"
	calls := ownerGlab(t, list, map[string]string{
		"1": `{"user_id":1001,"name":"` + mine + `","active":true}`,
	})
	if err := revokeOrphans(gitlab.Forge{HostName: "gitlab.example.com"}); err != nil {
		t.Fatal(err)
	}
	if got := deletes(calls); len(got) != 1 || got[0] != "1" {
		t.Fatalf("revoked %v, want only 1", got)
	}
}

// A revoke uses the name recorded with that token; a name GitLab does not
// confirm keeps the state, nothing is deleted.
func TestRevokeForgeUsesRecordedName(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s := &Sandbox{Name: "zero-x", State: t.TempDir()}
	s.write("forge", "gitlab", 0o600)
	s.write("forge.host", "gitlab.example.com", 0o600)
	s.write("forge.id", "77", 0o600)
	s.write("forge.label", "zero-x@h/0123456789abcdef", 0o600)

	calls := ownerGlab(t, "[]", map[string]string{"77": `{"user_id":1001,"name":"someone-else","active":true}`})
	if err := s.revokeForge(); err == nil || !strings.Contains(err.Error(), "zero did not revoke it") {
		t.Fatalf("mismatched name: %v", err)
	}
	if len(deletes(calls)) != 0 || s.read("forge.id") != "77" {
		t.Fatalf("deleted %v; state forge.id %q", deletes(calls), s.read("forge.id"))
	}
}
