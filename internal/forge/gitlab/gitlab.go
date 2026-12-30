// Package gitlab is the GitLab forge.
package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"

	"go.yaml.in/yaml/v3"
)

// Caps maps policy capabilities to fine-grained token permissions
// (D20, docs/architecture/07a). git.commit is local only.
var Caps = map[string][]string{
	"git.read":          {"read_project", "read_code", "download_code"},
	"git.commit":        {},
	"git.push":          {"push_code"},
	core.CapCIRun:       {"read_repository"}, // the gate compares the pushed commit with the default branch (#126)
	"gitlab.issue.read": {"read_work_item"},
	"gitlab.mr.read":    {"read_merge_request"},
	// no permission: the gate opens merge requests with its own token (#189)
	"gitlab.mr.create":     {},
	"gitlab.pipeline.read": {"read_pipeline", "read_job"},
}

// Tools maps the tools of GitLab's MCP endpoint that zero offers to
// the fine-grained token permissions GitLab checks for them (ADR 0043,
// MG14; checked with pocs/15-gitlab-mcp/tools-check.sh).
var Tools = map[string][]string{
	"get_project":          {"read_project"},
	"get_repository_file":  {"read_project", "read_code", "read_repository"},
	"list_repository_tree": {"read_project", "read_code", "read_repository"},
	"list_branches":        {"read_branch"},
	"list_tags":            {"read_repository_tag"},
	"list_commits":         {"read_project", "read_code"},
	"get_commit":           {"read_project", "read_code"},
	"list_merge_requests":  {"read_project", "read_merge_request"},
	"get_merge_request":    {"read_project", "read_merge_request"},
	"list_pipelines":       {"read_pipeline"},
	"get_pipeline":         {"read_project", "read_pipeline"},
	"get_job":              {"read_job"},
	"list_work_items":      {"read_work_item", "read_namespace"},
	"get_work_item":        {"read_work_item"},
	"search_labels":        {"read_project"},
}

// DefaultTools is the tool list of a workspace that sets none.
var DefaultTools = []string{
	"get_project", "get_repository_file", "list_repository_tree", "list_branches",
	"list_tags", "list_commits", "get_commit", "list_merge_requests",
	"get_merge_request", "list_pipelines", "get_pipeline", "get_job",
	"list_work_items", "get_work_item", "search_labels",
}

// ToolPermissions returns the token permissions the tools need.
func ToolPermissions(tools []string) ([]string, error) {
	var perms []string
	for _, t := range tools {
		p, ok := Tools[t]
		if !ok {
			return nil, fmt.Errorf("unknown gitlab tool %q", t)
		}
		for _, x := range p {
			if !slices.Contains(perms, x) {
				perms = append(perms, x)
			}
		}
	}
	return perms, nil
}

// remoteRe splits an origin URL into host and project path.
var remoteRe = regexp.MustCompile(`^(?:git@([^:/]+):|ssh://git@([^:/]+)(?::\d+)?/|https://(?:[^@/]+@)?([^/]+)/)(.+?)(?:\.git)?/?$`)

func ParseRemote(remote string) (host, path string, ok bool) {
	m := remoteRe.FindStringSubmatch(remote)
	if m == nil {
		return "", "", false
	}
	return m[1] + m[2] + m[3], m[4], true
}

const Com = "gitlab.com"

// gitlab mints tokens through the host's glab session for one GitLab
// instance: gitlab.com or any host glab is logged in to (ADR 0038).
type Forge struct{ HostName string }

func (Forge) Name() string     { return "gitlab" }
func (g Forge) Host() string   { return g.HostName }
func (Forge) TokenEnv() string { return "GITLAB_TOKEN" }
func (Forge) GitUser() string  { return "oauth2" }

// ToolURL is the forge's MCP endpoint.
func (g Forge) ToolURL() string { return "https://" + g.HostName + "/api/v4/mcp" }

// The credential holds the token only; the endpoints are in the sandbox's
// policy (forgePolicy), so one type serves every instance.
func (Forge) CredentialType() core.CredentialType {
	return core.CredentialType{
		ID:                    "zero-gitlab-token",
		DisplayName:           "zero GitLab token",
		Description:           "Per-sandbox fine-grained GitLab token",
		Category:              "source_control",
		Name:                  "token",
		CredentialDescription: "fine-grained project token minted by zero",
		Env:                   []string{"GITLAB_TOKEN"},
		Auth:                  "basic",
		Header:                "authorization",
	}
}

// Egress limits the forge host to the workspace's projects: the REST API by
// project id and by encoded path, and git fetch. Everything else on the host
// is refused: other projects, user and group API, GraphQL, MCP, snippets,
// web pages (#52). Pushes go through the push gate only (#95).
func (g Forge) Egress(paths []string) (allow, deny []core.EgressRule, err error) {
	for _, path := range paths {
		if strings.ContainsAny(path, "*?[]{}\\") {
			return nil, nil, fmt.Errorf("project path %q: not usable in an egress rule", path)
		}
		id, err := g.projectID(path)
		if err != nil {
			return nil, nil, err
		}
		allow = append(allow, ProjectRules(path, id)...)
	}
	deny = []core.EgressRule{
		{Method: "*", Path: "/**/git-receive-pack"},
		{Method: "GET", Path: "/**/info/refs", Query: map[string]string{"service": "git-receive-pack"}},
	}
	return allow, deny, nil
}

func ProjectRules(path string, id int64) (allow []core.EgressRule) {
	for _, p := range []string{fmt.Sprint(id), url.PathEscape(path)} {
		base := "/api/v4/projects/" + p
		allow = append(allow, core.EgressRule{Method: "GET", Path: base})
		for _, m := range []string{"GET", "HEAD", "POST"} {
			allow = append(allow, core.EgressRule{Method: m, Path: base + "/**"})
		}
	}
	return append(allow,
		core.EgressRule{Method: "GET", Path: "/" + path + ".git/info/refs"},
		core.EgressRule{Method: "POST", Path: "/" + path + ".git/git-upload-pack"})
}

func (g Forge) projectID(path string) (int64, error) {
	out, err := g.glab("api", "projects/"+url.PathEscape(path))
	if err != nil {
		return 0, fmt.Errorf("project %s: %w", path, err)
	}
	var proj struct{ ID int64 }
	if err := json.Unmarshal([]byte(out), &proj); err != nil || proj.ID == 0 {
		return 0, fmt.Errorf("project %s: bad response", path)
	}
	return proj.ID, nil
}

// glab sends PATs as PRIVATE-TOKEN, which OpenShell >= 0.1.8 does not
// substitute; as OAuth it sends Authorization: Bearer (ADR 0026, C46, #65).
// GITLAB_HOST: glab sends GITLAB_TOKEN only to that host and defaults to
// gitlab.com. The update check goes to gitlab.com, which the policy refuses
// (#239, PoC 50).
func (g Forge) Env() []string {
	return []string{"GLAB_IS_OAUTH2=true", "GITLAB_HOST=" + g.HostName, "GLAB_CHECK_UPDATE=false"}
}

func (g Forge) LoggedIn() error {
	if _, err := core.Sh("glab", "auth", "status", "--hostname", g.HostName); err != nil {
		if why := g.LoginProblem(); why != "" {
			return fmt.Errorf("%s; run: zero auth login --hostname %s", why, g.HostName)
		}
		return fmt.Errorf("glab is not logged in to %s; run: zero auth login --hostname %s", g.HostName, g.HostName)
	}
	return nil
}

// TokenEnv are the environment variables glab takes a token from before the
// stored login (glab auth login --help).
var TokenEnv = []string{"GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN"}

// LoginProblem is LoggedIn with glab's reason: "" when signed in.
func (g Forge) LoginProblem() string {
	cmd := exec.Command("glab", "auth", "status", "--hostname", g.HostName)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return ""
	}
	return LoginReason(string(out), os.Getenv)
}

// LoginReason says why glab's status check failed: glab's own failure line
// when it printed one, else its last line, else a token in the environment
// that glab may have used instead of the stored login. When both are known
// the environment hint is appended, because a refused token in the
// environment overrides the stored login (glab auth login --help).
func LoginReason(out string, getenv func(string) string) string {
	last := ""
	// glab's failure line starts with "x "; it may wrap onto the next lines,
	// indented by two spaces, which belong to it. The first such line is the
	// reason; a later "x " line is a further error and is not added.
	var msg []string
	for _, l := range strings.Split(out, "\n") {
		t := strings.TrimSpace(l)
		if r, ok := strings.CutPrefix(t, "x "); ok {
			if len(msg) > 0 {
				break
			}
			msg = append(msg, strings.TrimSpace(r))
			continue
		}
		if len(msg) > 0 {
			if t == "" || !strings.HasPrefix(l, "  ") || strings.HasPrefix(l, "   ") || strings.HasPrefix(t, "!") || t == "ERROR" {
				break
			}
			msg = append(msg, t)
			continue
		}
		if t != "" && t != "ERROR" {
			last = t
		}
	}
	if len(msg) > 0 {
		last = strings.Join(msg, " ")
	}
	for _, e := range TokenEnv {
		if getenv(e) != "" {
			if last == "" {
				return e + " in the environment is refused"
			}
			return last + " (" + e + " in the environment overrides the stored login)"
		}
	}
	if last == "" {
		return "glab auth status failed"
	}
	return last
}

// PlaintextLogin reports whether glab keeps this host's token in its config
// file instead of the OS keyring.
func (g Forge) PlaintextLogin() bool {
	dir, err := os.UserConfigDir()
	if err != nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(dir, "glab-cli", "config.yml"))
	if err != nil {
		return false
	}
	var c struct {
		Hosts map[string]struct {
			// glab writes "token: !!null <value>"; only the raw node keeps the value.
			Token yaml.Node `yaml:"token"`
		} `yaml:"hosts"`
	}
	return yaml.Unmarshal(b, &c) == nil && c.Hosts[g.HostName].Token.Value != ""
}

func (g Forge) glab(args ...string) (string, error) {
	return core.Sh("glab", append(args, "--hostname", g.HostName)...)
}

func (Forge) Permissions(caps, tools []string) ([]string, error) {
	perms := []string{"read_project"}
	for _, c := range caps {
		p, ok := Caps[c]
		if !ok {
			return nil, fmt.Errorf("unknown capability %q for gitlab", c)
		}
		for _, x := range p {
			if !slices.Contains(perms, x) {
				perms = append(perms, x)
			}
		}
	}
	tp, err := ToolPermissions(tools)
	if err != nil {
		return nil, err
	}
	for _, x := range tp {
		if !slices.Contains(perms, x) {
			perms = append(perms, x)
		}
	}
	return perms, nil
}

func (g Forge) Mint(label string, paths []string, perms []string) (core.MintedToken, error) {
	if _, err := g.signedIn(); err != nil {
		return core.MintedToken{}, fmt.Errorf("mint token: %w", err)
	}
	expires := time.Now().UTC().AddDate(0, 0, 2)
	var ids []int64
	for _, path := range paths {
		id, err := g.projectID(path)
		if err != nil {
			return core.MintedToken{}, err
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return core.MintedToken{}, fmt.Errorf("mint token: no project")
	}
	body, _ := json.Marshal(map[string]any{
		"name":       label,
		"expires_at": expires.Format("2006-01-02"),
		"granular_scopes": []map[string]any{{
			"access":      "selected_memberships",
			"permissions": perms,
			"project_ids": ids,
		}, {
			"access":      "user",
			"permissions": []string{"execute_mcp_tool"},
		}},
	})
	cmd := exec.Command("glab", "api", "-X", "POST", "/user/personal_access_tokens",
		"-H", "Content-Type: application/json", "--input", "-", "--hostname", g.HostName)
	cmd.Stdin = strings.NewReader(string(body))
	b, err := cmd.Output()
	if err != nil {
		// %v, not %w: a wrapped ExitError would make main exit silently.
		var stderr []byte
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = ee.Stderr
		}
		return core.MintedToken{}, fmt.Errorf("mint token (permissions %v): %v: %s", perms, err, strings.TrimSpace(string(stderr)))
	}
	var r struct {
		ID    int64
		Token string
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Token == "" {
		return core.MintedToken{}, fmt.Errorf("mint token: bad response")
	}
	return core.MintedToken{Secret: r.Token, ID: fmt.Sprint(r.ID), Name: label, Expires: expires}, nil
}

// StatusPermissions is the fixed, read-only permission list of the MR-status
// token (ADR 0103): it can read merge requests, pipelines, jobs and
// projects, nothing else. A test checks that none of these is a write
// permission.
var StatusPermissions = []string{"read_merge_request", "read_pipeline", "read_job", "read_project"}

// statusLabel is the name zero gives the host's MR-status token.
const statusLabel = "zero-mr-status"

// mintStatusToken is MintStatusToken as AuthLogin calls it; a variable so
// tests can fake the mint without shelling out to glab.
var mintStatusToken = func(g Forge) (core.MintedToken, error) { return g.mintStatusToken() }

// MintStatusToken mints the host's MR-status read token (ADR 0103): one
// account-wide token, not bound to any project, with StatusPermissions only.
// It is never written to a sandbox's state; the caller stores it in the OS
// keyring.
func (g Forge) MintStatusToken() (core.MintedToken, error) { return mintStatusToken(g) }

func (g Forge) mintStatusToken() (core.MintedToken, error) {
	if _, err := g.signedIn(); err != nil {
		return core.MintedToken{}, fmt.Errorf("mint status token: %w", err)
	}
	expires := time.Now().UTC().AddDate(0, 0, 30)
	body, _ := json.Marshal(map[string]any{
		"name":       statusLabel,
		"expires_at": expires.Format("2006-01-02"),
		"granular_scopes": []map[string]any{{
			"access":      "user",
			"permissions": StatusPermissions,
		}},
	})
	cmd := exec.Command("glab", "api", "-X", "POST", "/user/personal_access_tokens",
		"-H", "Content-Type: application/json", "--input", "-", "--hostname", g.HostName)
	cmd.Stdin = strings.NewReader(string(body))
	b, err := cmd.Output()
	if err != nil {
		var stderr []byte
		if ee, ok := err.(*exec.ExitError); ok {
			stderr = ee.Stderr
		}
		return core.MintedToken{}, fmt.Errorf("mint status token: %v: %s", err, strings.TrimSpace(string(stderr)))
	}
	var r struct {
		ID    int64
		Token string
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Token == "" {
		return core.MintedToken{}, fmt.Errorf("mint status token: bad response")
	}
	return core.MintedToken{Secret: r.Token, ID: fmt.Sprint(r.ID), Name: statusLabel, Expires: expires}, nil
}

// RevokeStatusToken revokes the host's MR-status token by id; see Revoke
// for the ownership and name checks (ADR 0075, ADR 0103).
func (g Forge) RevokeStatusToken(id string) error {
	return g.Revoke(id, statusLabel)
}

// Revoke revokes token id only if it is the signed-in user's own and has
// exactly the name zero minted it with (ADR 0075). A token that is gone, not
// active or not visible to this login is left alone; one of another owner or
// with another name is refused, never deleted.
func (g Forge) Revoke(id, name string) error {
	me, err := g.signedIn()
	if err != nil {
		return fmt.Errorf("revoke token %s: %w", id, err)
	}
	if name == "" || !tokenID.MatchString(id) {
		return fmt.Errorf("revoke token %q: no id or name recorded; zero did not revoke it", id)
	}
	out, err := g.glab("api", "/personal_access_tokens/"+id)
	if httpStatus(err, 401, 404) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("revoke token %s: %w", id, err)
	}
	var t struct {
		UserID int64 `json:"user_id"`
		Name   string
		Active bool
	}
	if err := json.Unmarshal([]byte(out), &t); err != nil {
		return fmt.Errorf("revoke token %s: glab's answer is not a token; zero did not revoke it", id)
	}
	switch {
	case t.UserID != me:
		return fmt.Errorf("revoke token %s: it is not yours; zero did not revoke it", id)
	case t.Name != name:
		return fmt.Errorf("revoke token %s: its name is not the one zero gave it (%s); zero did not revoke it", id, name)
	case !t.Active:
		return nil
	}
	if _, err := g.glab("api", "-X", "DELETE", "/personal_access_tokens/"+id); err != nil && !httpStatus(err, 401, 404) {
		return fmt.Errorf("revoke token %s: %w", id, err)
	}
	return nil
}

// tokenID is a GitLab token id: digits only, so it cannot change the path.
var tokenID = regexp.MustCompile(`^[0-9]{1,20}$`)

// httpStatus reports whether a glab error is one of these HTTP statuses.
// glab ends its message with "(HTTP 404)"; the error also carries the
// request path, so a bare number would match token ids too.
func httpStatus(err error, codes ...int) bool {
	if err == nil {
		return false
	}
	for _, c := range codes {
		if strings.Contains(err.Error(), fmt.Sprintf("(HTTP %d)", c)) {
			return true
		}
	}
	return false
}

// signedIn is the id of the user glab is signed in as. Every token zero
// lists, checks or revokes must be this user's (ADR 0076).
func (g Forge) signedIn() (int64, error) {
	me, _, err := g.whoami()
	return me, err
}

func (g Forge) whoami() (id int64, admin bool, err error) {
	out, err := g.glab("api", "/user")
	if err != nil {
		return 0, false, fmt.Errorf("who is signed in to %s: %w", g.HostName, err)
	}
	var me struct {
		ID      int64
		IsAdmin bool `json:"is_admin"`
	}
	if err := json.Unmarshal([]byte(out), &me); err != nil || me.ID == 0 {
		return 0, false, fmt.Errorf("glab did not say who is signed in to %s; check: glab api --hostname %s /user", g.HostName, g.HostName)
	}
	return me.ID, me.IsAdmin, nil
}

// AdminRights reports whether glab's login has administrator rights right
// now, so it could reach every user's tokens: an administrator account while
// the instance's Admin Mode is off, or a login with the admin_mode scope.
// zero uses the login all the same; it only warns (ADR 0076). An answer
// that cannot be read counts as administrator rights.
func (g Forge) AdminRights() (bool, error) {
	_, admin, err := g.whoami()
	if err != nil || !admin {
		return false, err
	}
	_, err = g.glab("api", "/application/settings")
	switch {
	case err == nil:
		return true, nil
	case httpStatus(err, 403):
		return false, nil
	}
	return true, fmt.Errorf("could not tell whether glab's login on %s has administrator rights: %w", g.HostName, err)
}

// AdminWarning is the warning for a login with administrator rights.
func (g Forge) AdminWarning() string {
	return "glab's login on " + g.HostName + " has administrator rights: it could reach every user's tokens. zero only touches its own recorded tokens of your user (ADR 0076); recommended: turn on Admin Mode on the instance (Admin area > Settings > General > Sign-in restrictions)"
}

// Tokens lists the signed-in user's own active tokens. For an administrator
// GitLab lists every user's tokens without user_id; zero must never see, let
// alone revoke, another person's tokens (#231).
func (g Forge) Tokens() ([]core.Token, error) {
	me, err := g.signedIn()
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}
	out, err := g.glab("api", "--paginate", fmt.Sprintf("/personal_access_tokens?state=active&per_page=100&user_id=%d", me))
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}
	toks, err := parseTokens(out, me)
	if err != nil {
		return nil, fmt.Errorf("list tokens on %s: %w; check: glab api --hostname %s /personal_access_tokens", g.HostName, err, g.HostName)
	}
	return toks, nil
}

// parseTokens reads `glab api --paginate` output, one JSON array per page,
// and keeps only the tokens of user me.
func parseTokens(out string, me int64) ([]core.Token, error) {
	dec := json.NewDecoder(strings.NewReader(out))
	var toks []core.Token
	for {
		var page []struct {
			ID        int64
			UserID    int64 `json:"user_id"`
			Name      string
			ExpiresAt string `json:"expires_at"`
		}
		err := dec.Decode(&page)
		if errors.Is(err, io.EOF) {
			return toks, nil
		}
		if err != nil {
			return nil, errors.New("glab's answer is not a list of tokens")
		}
		for _, t := range page {
			if t.UserID != me {
				continue
			}
			// GitLab tokens expire at the start of expires_at (UTC).
			exp, _ := time.Parse("2006-01-02", t.ExpiresAt)
			toks = append(toks, core.Token{ID: fmt.Sprint(t.ID), Name: t.Name, Expires: exp})
		}
	}
}

func (g Forge) DefinitionChanged(token, path, sha string) (string, error) {
	return DefinitionChanged("https://"+g.HostName+"/api/v4", token, path, sha)
}

// MaxCompareFiles: a comparison with this many files or more counts as not
// known. gitlab.com listed 633 files in full and cut at 3000 with
// compare_timeout set (2026-11-23); the margin is for instances set lower.
const MaxCompareFiles = 300

// DefinitionChanged compares sha with the project's default branch from
// their merge base, so the definition the pipeline starts from was on the
// default branch once.
func DefinitionChanged(api, token, path, sha string) (string, error) {
	get := func(rest string, v any) error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/projects/"+url.PathEscape(path)+rest, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return fmt.Errorf("forge not reached")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("forge answered %d", resp.StatusCode)
		}
		return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(v)
	}
	var p struct {
		DefaultBranch string `json:"default_branch"`
		CIConfigPath  string `json:"ci_config_path"`
	}
	if err := get("", &p); err != nil {
		return "", err
	}
	if p.DefaultBranch == "" {
		return "", fmt.Errorf("no default branch")
	}
	var c struct {
		Timeout bool `json:"compare_timeout"`
		Diffs   []struct {
			Old string `json:"old_path"`
			New string `json:"new_path"`
		} `json:"diffs"`
	}
	q := url.Values{"from": {p.DefaultBranch}, "to": {sha}, "straight": {"false"}}
	if err := get("/repository/compare?"+q.Encode(), &c); err != nil {
		return "", err
	}
	if c.Timeout || len(c.Diffs) >= MaxCompareFiles {
		return "", fmt.Errorf("comparison incomplete")
	}
	for _, d := range c.Diffs {
		for _, f := range []string{d.Old, d.New} {
			if DefinitionFile(f, p.CIConfigPath) {
				return f, nil
			}
		}
	}
	return "", nil
}

// DefinitionFile reports whether a change of file can change what a
// pipeline does before any job runs: the project's CI config file, anything
// under .gitlab/, and every YAML file (a local include must be one).
func DefinitionFile(file, ciConfig string) bool {
	if ciConfig = strings.TrimPrefix(ciConfig, "/"); ciConfig == "" {
		ciConfig = ".gitlab-ci.yml"
	}
	l := strings.ToLower(file)
	return file == ciConfig || strings.HasPrefix(file, ".gitlab/") ||
		strings.HasSuffix(l, ".yml") || strings.HasSuffix(l, ".yaml")
}

func (g Forge) Guardrails(path string) ([]string, error) {
	out, err := g.glab("api", "projects/"+url.PathEscape(path))
	if err != nil {
		return nil, fmt.Errorf("project %s: %w", path, err)
	}
	var p struct {
		DefaultBranch                    string `json:"default_branch"`
		OnlyAllowMergeIfPipelineSucceeds bool   `json:"only_allow_merge_if_pipeline_succeeds"`
	}
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		return nil, fmt.Errorf("project %s: bad response", path)
	}
	var missing []string
	if !p.OnlyAllowMergeIfPipelineSucceeds {
		missing = append(missing, "merge allowed without green pipeline")
	}
	out, err = g.glab("api", "projects/"+url.PathEscape(path)+"/protected_branches/"+url.PathEscape(p.DefaultBranch))
	if err != nil {
		return append(missing, p.DefaultBranch+" not protected"), nil
	}
	var b struct {
		Push []struct {
			AccessLevel int `json:"access_level"`
		} `json:"push_access_levels"`
		AllowForcePush bool `json:"allow_force_push"`
	}
	if err := json.Unmarshal([]byte(out), &b); err != nil {
		return nil, fmt.Errorf("protected branch: bad response")
	}
	for _, l := range b.Push {
		if l.AccessLevel != 0 {
			missing = append(missing, p.DefaultBranch+" allows direct push")
			break
		}
	}
	if b.AllowForcePush {
		missing = append(missing, p.DefaultBranch+" allows force push")
	}
	// A pipeline on an agent branch can read every CI variable that is not protected (P14).
	if out, err = g.glab("api", "--paginate", "projects/"+url.PathEscape(path)+"/variables"); err == nil {
		var vars []struct {
			Key       string `json:"key"`
			Protected bool   `json:"protected"`
		}
		if json.Unmarshal([]byte(out), &vars) == nil {
			for _, v := range vars {
				if !v.Protected {
					missing = append(missing, "CI variable "+v.Key+" not protected")
				}
			}
		}
	}
	return missing, nil
}

// OpenMR opens a merge request from branch into main of the project in dir,
// a git checkout whose origin is on this host, and returns its URL. The
// branch must already be pushed. zero never merges it (ADR 0089).
func (g Forge) OpenMR(dir, branch, title, body string) (string, error) {
	path := repoPath(dir)
	if path == "" {
		return "", fmt.Errorf("the origin of %s is not a GitLab repo zero can read; check: git -C %s remote get-url origin", dir, dir)
	}
	cmd := exec.Command("glab", "mr", "create", "--repo", g.HostName+"/"+path,
		"--source-branch", branch, "--target-branch", "main",
		"--title", title, "--description", body, "--push=false", "--yes", "--remove-source-branch=false")
	cmd.Dir = dir
	var out, errBuf strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(errBuf.String())
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("glab mr create: %s", detail)
	}
	for _, f := range strings.Fields(out.String()) {
		if strings.HasPrefix(f, "https://") && strings.Contains(f, "/-/merge_requests/") {
			return f, nil
		}
	}
	return "", fmt.Errorf("glab mr create did not print a merge request URL: %s", strings.TrimSpace(out.String()))
}

// repoPath is the project path of the origin of the checkout in dir, as
// glab's --repo takes it. Only a GitLab origin is read (ParseRemote).
func repoPath(dir string) string {
	out, err := core.Sh("git", "-C", dir, "config", "--get", "remote.origin.url")
	if err != nil {
		return ""
	}
	_, p, _ := ParseRemote(out)
	return p
}
