package gitlab

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestGitlabHost(t *testing.T) {
	h, p, ok := ParseRemote("ssh://git@git.example.org:2222/a/b.git")
	if !ok || h != "git.example.org" || p != "a/b" {
		t.Fatalf("parseRemote = %q %q %v", h, p, ok)
	}
	if len(Forge{HostName: h}.CredentialType().Hosts) != 0 {
		t.Error("the token credential must not carry a host: profile endpoints add to the sandbox's rules")
	}
}

func TestGitlabEnv(t *testing.T) {
	got := Forge{HostName: "gitlab.example.com"}.Env()
	want := []string{"GLAB_IS_OAUTH2=true", "GITLAB_HOST=gitlab.example.com", "GLAB_CHECK_UPDATE=false"}
	if !slices.Equal(got, want) {
		t.Fatalf("Env() = %v, want %v", got, want)
	}
}

func TestGitlabToolPermissions(t *testing.T) {
	got, err := ToolPermissions([]string{"get_project", "list_commits", "get_commit", "list_branches"})
	if err != nil || strings.Join(got, " ") != "read_project read_code read_branch" {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, _ := ToolPermissions([]string{"list_branches"}); strings.Join(got, " ") != "read_branch" {
		t.Fatalf("one tool: %v", got)
	}
	if _, err := ToolPermissions([]string{"get_project", "save_note"}); err == nil {
		t.Fatal("tool without entry accepted")
	}
	// the list pocs/15-gitlab-mcp/tools-check.sh was run with (#131)
	const all = "read_project read_code read_repository read_branch read_repository_tag read_merge_request read_pipeline read_job read_work_item read_namespace"
	if got, err := ToolPermissions(DefaultTools); err != nil || strings.Join(got, " ") != all {
		t.Fatalf("default list: %v, %v", got, err)
	}
	if len(Tools) != len(DefaultTools) {
		t.Fatalf("%d tools in the table, %d in the default list", len(Tools), len(DefaultTools))
	}
	b, err := os.ReadFile("../../../pocs/15-gitlab-mcp/default-tools.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(strings.Fields(string(b)), DefaultTools) {
		t.Fatal("default list differs from pocs/15-gitlab-mcp/default-tools.txt")
	}
}

// TestStatusPermissionsAreReadOnly: the MR-status token (ADR 0103) must never
// carry a permission that can change anything on the forge.
func TestStatusPermissionsAreReadOnly(t *testing.T) {
	if len(StatusPermissions) == 0 {
		t.Fatal("StatusPermissions is empty")
	}
	want := []string{"read_merge_request", "read_pipeline", "read_job", "read_project"}
	if !slices.Equal(StatusPermissions, want) {
		t.Fatalf("StatusPermissions = %v, want %v", StatusPermissions, want)
	}
	for _, p := range StatusPermissions {
		if !strings.HasPrefix(p, "read_") {
			t.Errorf("status permission %q is not a read permission", p)
		}
	}
}

// TestMintStatusTokenRequestsReadOnlyScopes: the mint call asks for exactly
// StatusPermissions, account-wide (no project id: a status read is not one
// project's). AuthLogin failing to sign in (no glab) is covered elsewhere;
// this only checks that MintStatusToken refuses before shelling out when
// not signed in, same as Mint.
func TestMintStatusTokenRefusesWhenNotSignedIn(t *testing.T) {
	prev := glabRun
	t.Cleanup(func() { glabRun = prev })
	glabRun = func(args ...string) (string, error) { return "", errFake }
	if _, err := (Forge{HostName: "gitlab.example.test"}).MintStatusToken(); err == nil {
		t.Fatal("mint without a signed-in user accepted")
	}
}

func TestDefinitionFile(t *testing.T) {
	for f, want := range map[string]bool{
		".gitlab-ci.yml": true, "ci/build.yaml": true, "deploy/app.YML": true, ".gitlab/CODEOWNERS": true,
		"ci/pipeline.conf": true, "main.go": false, "Makefile": false, "docs/yml.md": false,
	} {
		if got := DefinitionFile(f, "ci/pipeline.conf"); got != want {
			t.Errorf("%s: got %v, want %v", f, got, want)
		}
	}
	if !DefinitionFile("ci/pipeline.conf", "/ci/pipeline.conf") {
		t.Error("ci_config_path with a leading / not matched")
	}
	if DefinitionFile("ci/pipeline.conf", "") {
		t.Error("ci/pipeline.conf is no definition file without ci_config_path")
	}
}

func TestDefinitionChanged(t *testing.T) {
	var compare, config string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("authorization %q", r.Header.Get("Authorization"))
		}
		switch r.URL.EscapedPath() {
		case "/projects/g%2Fp":
			fmt.Fprintf(w, `{"default_branch":"main","ci_config_path":%q}`, config)
		case "/projects/g%2Fp/repository/compare":
			if q := r.URL.Query(); q.Get("from") != "main" || q.Get("to") != "abc" || q.Get("straight") != "false" {
				t.Errorf("query %s", r.URL.RawQuery)
			}
			w.WriteHeader(status)
			io.WriteString(w, compare)
		default:
			t.Errorf("path %s", r.URL.EscapedPath())
		}
	}))
	defer srv.Close()
	many := `{"diffs":[` + strings.Repeat(`{"old_path":"a","new_path":"a"},`, MaxCompareFiles-1) + `{"old_path":"a","new_path":"a"}]}`
	for _, c := range []struct {
		name, compare, config string
		status                int
		file                  string
		err                   bool
	}{
		{"code only", `{"diffs":[{"old_path":"main.go","new_path":"main.go"}]}`, "", 200, "", false},
		{"ci file", `{"diffs":[{"old_path":"main.go","new_path":"main.go"},{"old_path":".gitlab-ci.yml","new_path":".gitlab-ci.yml"}]}`, "", 200, ".gitlab-ci.yml", false},
		{"renamed away", `{"diffs":[{"old_path":"ci.yml","new_path":"ci.txt"}]}`, "", 200, "ci.yml", false},
		{"config path", `{"diffs":[{"old_path":"build/ci","new_path":"build/ci"}]}`, "build/ci", 200, "build/ci", false},
		{"timeout", `{"compare_timeout":true,"diffs":[]}`, "", 200, "", true},
		{"too many", many, "", 200, "", true},
		{"refused", `{}`, "", 403, "", true},
		{"no json", `<html>`, "", 200, "", true},
	} {
		compare, config, status = c.compare, c.config, c.status
		file, err := DefinitionChanged(srv.URL, "tok", "g/p", "abc")
		if file != c.file || (err != nil) != c.err {
			t.Errorf("%s: got %q, %v", c.name, file, err)
		}
	}
}

func TestParseTokens(t *testing.T) {
	// glab --paginate prints one JSON array per page, back to back (#231).
	out := `[{"id":1,"user_id":1001,"name":"zero-a@h","expires_at":"2027-01-05"},{"id":2,"user_id":9,"name":"zero-b@h","expires_at":"2027-01-05"}]` +
		`[{"id":3,"user_id":1001,"name":"glab","expires_at":null}]` + "\n" +
		`[{"id":4,"user_id":12,"name":"zero-c@h"}]`
	toks, err := parseTokens(out, 1001)
	if err != nil {
		t.Fatal(err)
	}
	if len(toks) != 2 || toks[0].ID != "1" || toks[1].ID != "3" {
		t.Fatalf("got %+v, want only user 1001's tokens 1 and 3", toks)
	}
	if toks[0].Expires.IsZero() || !toks[1].Expires.IsZero() {
		t.Errorf("expiry: %+v", toks)
	}
	if toks, err := parseTokens("", 1001); err != nil || len(toks) != 0 {
		t.Errorf("empty answer: %v, %v", toks, err)
	}
	for _, bad := range []string{`{"message":"401 Unauthorized"}`, `[{"id":1}]garbage`, `<html>`} {
		if _, err := parseTokens(bad, 1001); err == nil || strings.Contains(err.Error(), "Unauthorized") {
			t.Errorf("%q: got %v, want a plain refusal", bad, err)
		}
	}
}

// fakeGlab puts a glab on PATH that answers /user with user, each
// /personal_access_tokens/<id> GET with tokens[id] ("" = HTTP 401), logs
// every call, and returns the log's path.
func fakeGlab(t *testing.T, user string, tokens map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	sh := "#!/bin/sh\necho \"$*\" >> " + calls + "\ncase \"$*\" in\n" +
		"'api /user '*) echo '" + user + "';;\n" +
		"'api -X DELETE '*) ;;\n"
	for id, body := range tokens {
		if body == "" {
			sh += "'api /personal_access_tokens/" + id + " '*) echo 'glab: 401 Unauthorized (HTTP 401)' >&2; exit 1;;\n"
		} else {
			sh += "'api /personal_access_tokens/" + id + " '*) echo '" + body + "';;\n"
		}
	}
	sh += "*) echo 'unexpected call' >&2; exit 1;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return calls
}

func deleted(t *testing.T, calls string) bool {
	b, _ := os.ReadFile(calls)
	return strings.Contains(string(b), "-X DELETE")
}

func TestRevokeOnlyOwnNamedTokens(t *testing.T) {
	const me = `{"id":1001}`
	cases := []struct {
		name, id, label, token, err string
		del                         bool
	}{
		{"own, named, active", "77", "zero-x@h/0123456789abcdef", `{"user_id":1001,"name":"zero-x@h/0123456789abcdef","active":true}`, "", true},
		{"own, already revoked", "77", "zero-x@h/0123456789abcdef", `{"user_id":1001,"name":"zero-x@h/0123456789abcdef","active":false}`, "", false},
		{"another user's", "77", "zero-x@h/0123456789abcdef", `{"user_id":2002,"name":"zero-x@h/0123456789abcdef","active":true}`, "it is not yours; zero did not revoke it", false},
		{"own, other name", "77", "zero-x@h/0123456789abcdef", `{"user_id":1001,"name":"cursor","active":true}`, "its name is not the one zero gave it", false},
		{"gone or not visible", "77", "zero-x@h/0123456789abcdef", "", "", false},
		{"not a token", "77", "zero-x@h/0123456789abcdef", `<html>`, "zero did not revoke it", false},
		{"no name recorded", "77", "", `{"user_id":1001,"name":"x","active":true}`, "no id or name recorded", false},
		{"id that is not a number", "77/../users", "zero-x@h/0123456789abcdef", "", "no id or name recorded", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := fakeGlab(t, me, map[string]string{"77": c.token})
			err := Forge{HostName: "gitlab.example.com"}.Revoke(c.id, c.label)
			if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
				t.Fatalf("err %v, want %q", err, c.err)
			}
			if got := deleted(t, calls); got != c.del {
				t.Fatalf("DELETE sent: %v, want %v", got, c.del)
			}
		})
	}
}

// An administrator login is used (ADR 0076), and zero still touches only the
// signed-in user's own token with the recorded name.
func TestAdministratorLoginOnlyOwnTokens(t *testing.T) {
	calls := fakeGlab(t, `{"id":1,"is_admin":true}`, map[string]string{
		"77": `{"user_id":1,"name":"n","active":true}`,
		"88": `{"user_id":2,"name":"n","active":true}`,
	})
	f := Forge{HostName: "gitlab.example.com"}
	if err := f.Revoke("88", "n"); err == nil || !strings.Contains(err.Error(), "not yours") {
		t.Errorf("another user's token under an admin login: %v", err)
	}
	if deleted(t, calls) {
		t.Fatal("another user's token was deleted")
	}
	if err := f.Revoke("77", "n"); err != nil || !deleted(t, calls) {
		t.Errorf("own token under an admin login: %v, deleted %v", err, deleted(t, calls))
	}
}

func TestAdminRights(t *testing.T) {
	for _, c := range []struct {
		name, user, settings string
		want                 bool
		err                  bool
	}{
		{"normal user: no settings call", `{"id":1}`, "exit 9", false, false},
		{"admin, Admin Mode off", `{"id":1,"is_admin":true}`, "echo '{}'", true, false},
		{"admin, Admin Mode on", `{"id":1,"is_admin":true}`, "echo 'glab: 403 Forbidden (HTTP 403)' >&2; exit 1", false, false},
		{"admin, unreadable answer", `{"id":1,"is_admin":true}`, "echo 'glab: 502 Bad Gateway (HTTP 502)' >&2; exit 1", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			sh := "#!/bin/sh\ncase \"$*\" in\n'api /user '*) echo '" + c.user + "';;\n'api /application/settings '*) " + c.settings + ";;\n*) exit 1;;\nesac\n"
			if err := os.WriteFile(filepath.Join(dir, "glab"), []byte(sh), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
			got, err := Forge{HostName: "gitlab.example.com"}.AdminRights()
			if got != c.want || (err != nil) != c.err {
				t.Errorf("got %v, %v", got, err)
			}
		})
	}
	w := Forge{HostName: "gitlab.example.com"}.AdminWarning()
	for _, want := range []string{"gitlab.example.com", "administrator rights", "Admin Mode", "Admin area > Settings > General > Sign-in restrictions"} {
		if !strings.Contains(w, want) {
			t.Errorf("warning lacks %q: %s", want, w)
		}
	}
}

func TestHTTPStatus(t *testing.T) {
	path := errors.New("glab api /personal_access_tokens/14012 --hostname h: glab: 500 Internal Server Error (HTTP 500)")
	if httpStatus(path, 401, 404) {
		t.Error("a token id containing 401 was read as HTTP 401")
	}
	if !httpStatus(errors.New("glab: 401 Unauthorized (HTTP 401)"), 401, 404) || httpStatus(nil, 401) {
		t.Error("HTTP 401 not recognised, or nil was")
	}
}

// The agent's token never carries create_merge_request: gitlab.mr.create maps
// to no permission, the gate opens merge requests with a token of its own (#189).
func TestMRCreateNotInAgentToken(t *testing.T) {
	perms, err := Forge{}.Permissions([]string{"gitlab.mr.create", "git.read"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(perms, "create_merge_request") {
		t.Fatalf("agent perms = %v", perms)
	}
}
