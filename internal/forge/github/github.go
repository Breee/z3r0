// Package github is the GitHub forge (github.com). It implements core.ForgeHost
// without network access: token minting needs a GitHub App installation
// (#186, PoC 33) and is not built yet, so those methods say so.
package github

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Breee/z3r0/internal/core"
)

// Host is the only GitHub host this forge serves.
const Host = "github.com"

// ErrNotBuilt is returned by the methods that need a GitHub App installation
// token (minting, listing, revoking, guardrails). Their live checks are
// pending (#186).
var ErrNotBuilt = errors.New("github forge: token minting needs the GitHub App, not built yet (#186, pocs/33-github-forge)")

// Caps maps policy capabilities to GitHub App permissions (the names of the
// REST permission keys). git.read, git.commit and git.push are shared with
// every forge (interfaces.md section 6). ci.run adds nothing: GitHub starts
// workflows on a push by itself, and the gate has no ci.skip here.
var Caps = map[string][]string{
	"git.read":            {"contents:read"},
	"git.commit":          {},
	"git.push":            {"contents:write"},
	core.CapCIRun:         {},
	"github.issue.read":   {"issues:read"},
	"github.pr.read":      {"pull_requests:read"},
	"github.pr.create":    {"pull_requests:write"},
	"github.actions.read": {"actions:read"},
}

// remoteRe matches an origin URL of github.com: scp-like, ssh and https.
var remoteRe = regexp.MustCompile(`^(?:git@github\.com:|ssh://git@github\.com(?::\d+)?/|https://(?:[^@/]+@)?github\.com/)([^/]+/[^/]+?)(?:\.git)?/?$`)

// ParseRemote returns the owner/repo path of a github.com origin URL.
func ParseRemote(remote string) (path string, ok bool) {
	m := remoteRe.FindStringSubmatch(strings.TrimSpace(remote))
	if m == nil {
		return "", false
	}
	return m[1], true
}

// Forge is github.com. It has no per-instance state.
type Forge struct{}

var _ core.ForgeHost = Forge{}

func (Forge) Name() string     { return "github" }
func (Forge) Host() string     { return Host }
func (Forge) TokenEnv() string { return "GITHUB_TOKEN" }
func (Forge) GitUser() string  { return "x-access-token" }

// ToolURL is empty: GitHub's tool server (MCP) is not confirmed for an
// installation token (#186).
func (Forge) ToolURL() string { return "" }

// CredentialType is the sandbox credential that carries the installation token.
func (Forge) CredentialType() core.CredentialType {
	return core.CredentialType{
		ID:                    "zero-github-token",
		DisplayName:           "zero GitHub token",
		Description:           "Per-sandbox GitHub App installation token",
		Category:              "source_control",
		Name:                  "token",
		CredentialDescription: "installation token minted by zero, one hour",
		Env:                   []string{"GITHUB_TOKEN"},
		Auth:                  "basic",
		Header:                "authorization",
	}
}

// Egress allows git fetch from the repositories at paths (owner/repo) and
// refuses the receive-pack endpoint: pushes go through the push gate only.
// REST API reach (api.github.com) is not in these rules: its host is a
// separate decision (#186).
func (Forge) Egress(paths []string) (allow, deny []core.EgressRule, err error) {
	for _, path := range paths {
		if !validPath(path) {
			return nil, nil, fmt.Errorf("repository %q: want owner/repo", path)
		}
		allow = append(allow,
			core.EgressRule{Method: "GET", Path: "/" + path + ".git/info/refs"},
			core.EgressRule{Method: "POST", Path: "/" + path + ".git/git-upload-pack"})
	}
	deny = []core.EgressRule{
		{Method: "*", Path: "/**/git-receive-pack"},
		{Method: "GET", Path: "/**/info/refs", Query: map[string]string{"service": "git-receive-pack"}},
	}
	return allow, deny, nil
}

// validPath is owner/repo with no glob characters, usable in an egress rule.
func validPath(path string) bool {
	if strings.ContainsAny(path, "*?[]{}\\") {
		return false
	}
	owner, repo, ok := strings.Cut(path, "/")
	return ok && owner != "" && repo != "" && !strings.Contains(repo, "/")
}

// LoggedIn is not known until the GitHub App is set up (#186).
func (Forge) LoggedIn() error { return ErrNotBuilt }

// Env is empty: git and the sandbox need nothing beyond the token.
func (Forge) Env() []string { return nil }

// Permissions maps capabilities to GitHub App permissions. Tools are not
// offered yet, so any tool is an error.
func (Forge) Permissions(caps, tools []string) ([]string, error) {
	perms := []string{"metadata:read"}
	for _, c := range caps {
		p, ok := Caps[c]
		if !ok {
			return nil, fmt.Errorf("unknown capability %q for github", c)
		}
		for _, x := range p {
			if !slices.Contains(perms, x) {
				perms = append(perms, x)
			}
		}
	}
	if len(tools) > 0 {
		return nil, fmt.Errorf("unknown github tool %q", tools[0])
	}
	return perms, nil
}

func (Forge) Mint(string, []string, []string) (string, string, error) { return "", "", ErrNotBuilt }
func (Forge) Revoke(string, string) error                             { return ErrNotBuilt }
func (Forge) Tokens() ([]core.Token, error)                           { return nil, ErrNotBuilt }

// AdminRights is false: a GitHub App has no administrator reach over other
// users' tokens.
func (Forge) AdminRights() (bool, error) { return false, nil }
func (Forge) AdminWarning() string       { return "" }

func (Forge) DefinitionChanged(string, string, string) (string, error) { return "", ErrNotBuilt }
func (Forge) Guardrails(string) ([]string, error)                      { return nil, ErrNotBuilt }
