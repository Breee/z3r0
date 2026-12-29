package zero

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/model/litellm"
)

// Tool path through the model proxy (ADR 0055, PoC 27): a workspace with
// models and tools gets its own entry among the proxy's MCP servers. The
// entry points at the forge's MCP endpoint and carries a token of its own,
// minted for the tools only; the token lives in the proxy's environment,
// never in the sandbox. The sandbox's proxy key names the entry and the tools.

// mcpProvider is the first core.ToolProvider: the workspace's tools through
// the model proxy's MCP entry (Grant syncs the token, Revoke removes it).
type mcpProvider struct{ s *Sandbox }

var _ core.ToolProvider = mcpProvider{}

func (m mcpProvider) Name() string { return "mcp" }

// Grant makes the workspace's tool token match its tool list. Without the
// proxy path the tools are revoked and no server is returned.
func (m mcpProvider) Grant(ws string) (core.ToolAccess, error) {
	if err := m.s.syncMCP(); err != nil {
		return core.ToolAccess{}, err
	}
	if !m.s.proxyTools() {
		return core.ToolAccess{}, nil
	}
	return core.ToolAccess{Servers: []core.ToolServer{{Name: litellm.MCPName(ws), URL: m.s.read("mcp.url")}}}, nil
}

// Revoke removes the workspace's tool token.
func (m mcpProvider) Revoke(ws string) error { return m.s.revokeMCP() }

// proxyTools says whether the workspace's tools go through the model proxy.
func (s *Sandbox) proxyTools() bool { return len(s.Models) > 0 && len(s.Tools) > 0 }

// syncMCP makes the workspace's tool token match its tool list: minted when
// missing, when the list changed or when it ends soon; revoked when the
// tools no longer go through the proxy.
func (s *Sandbox) syncMCP() error {
	f := s.forge()
	old := s.read("mcp.url")
	if f != nil && toolURLChanged(old, f.ToolURL()) {
		return fmt.Errorf("tools: the forge of workspace %s changed (%s, was %s); run: zero rm, then zero up", s.Name, f.ToolURL(), old)
	}
	if !s.proxyTools() || f == nil {
		return s.revokeMCP()
	}
	want, id := strings.Join(s.Tools, " "), s.read("mcp.id")
	if id != "" && s.read("mcp.tools") == want && s.read("mcp.token") != "" && s.read("mcp.url") == f.ToolURL() {
		toks, err := f.Tokens()
		if err != nil {
			return err
		}
		for _, t := range toks {
			if t.ID == id && time.Until(t.Expires) > renewBefore {
				return nil
			}
		}
	}
	perms, err := gitlab.ToolPermissions(s.Tools)
	if err != nil {
		return err
	}
	if !slices.Contains(perms, "read_project") {
		perms = append([]string{"read_project"}, perms...)
	}
	// The marker lets revokeUnrecorded find the token if zero dies before
	// its ID is written down. The old token keeps its own name.
	oldName := s.label("mcp")
	name, err := s.beginMint()
	if err != nil {
		return err
	}
	tok, err := f.Mint(name, s.forgePaths(), perms)
	if err != nil {
		return fmt.Errorf("token for the workspace's tools: %w", err)
	}
	// The token file appears whole or not at all: another zero up reads it
	// without this sandbox's lock. The ID comes last.
	tmp := s.path("mcp.token.new")
	err = os.WriteFile(tmp, []byte(tok.Secret), 0o600)
	if err == nil {
		err = os.Rename(tmp, s.path("mcp.token"))
	}
	for _, kv := range [][2]string{{"mcp.tools", want}, {"mcp.url", f.ToolURL()}, {"mcp.minted", time.Now().UTC().Format(time.RFC3339)}, {"mcp.label", tok.Name}, {"mcp.id", tok.ID}} {
		if err == nil {
			err = s.write(kv[0], kv[1], 0o600)
		}
	}
	if err != nil {
		f.Revoke(tok.ID, tok.Name)
		return err
	}
	os.Remove(s.path("forge.minting"))
	if id != "" {
		return f.Revoke(id, oldName)
	}
	return nil
}

// toolURLChanged reports a recorded tool URL from another forge. An empty
// record means no URL was written yet, so the token is re-minted as before.
func toolURLChanged(recorded, current string) bool {
	return recorded != "" && recorded != current
}

// revokeMCP revokes the workspace's tool token and forgets it.
func (s *Sandbox) revokeMCP() error {
	id := s.read("mcp.id")
	if id != "" {
		f := s.forge()
		if f == nil {
			return fmt.Errorf("tool token %s is not revoked, the forge is not recorded: revoke it on the forge", id)
		}
		if err := f.Revoke(id, s.label("mcp")); err != nil {
			return err
		}
	}
	for _, n := range []string{"mcp.id", "mcp.label", "mcp.token", "mcp.tools", "mcp.url", "mcp.minted"} {
		os.Remove(s.path(n))
	}
	return nil
}

// mcpAged says whether the tool token may have ended: the forge ends it one
// to two days after it was made, and only zero up makes a new one.
func (s *Sandbox) mcpAged() bool {
	t, err := time.Parse(time.RFC3339, s.read("mcp.minted"))
	return err != nil || time.Since(t) > 24*time.Hour
}
