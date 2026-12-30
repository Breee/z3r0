package zero

import (
	"fmt"
	"os"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// Tool path (ADR 0055, PoC 27, ADR 0105). The bundled proxy's MCP entry is
// gone: a workspace's tools through LiteLLM are the external proxy's MCP
// servers, which zero does not configure. So zero mints no tool token any more,
// and a token minted by an earlier zero is revoked at the next zero up. The
// relay (ADR 0098) for MCP servers granted in the approved policy is unchanged.

// mcpProvider is the workspace's tool path. Grant returns no server: the
// tools are the external LiteLLM's, not zero's.
type mcpProvider struct{ s *Sandbox }

var _ core.ToolProvider = mcpProvider{}

func (m mcpProvider) Name() string { return "mcp" }

// Grant revokes any tool token zero minted earlier and returns no servers.
func (m mcpProvider) Grant(ws string) (core.ToolAccess, error) {
	if err := m.s.syncMCP(); err != nil {
		return core.ToolAccess{}, err
	}
	return core.ToolAccess{}, nil
}

// Revoke removes the workspace's tool token.
func (m mcpProvider) Revoke(ws string) error { return m.s.revokeMCP() }

// syncMCP revokes a tool token that zero minted before ADR 0105. None is made.
func (s *Sandbox) syncMCP() error {
	return s.revokeMCP()
}

// toolURLChanged reports a recorded tool URL from another forge. An empty
// record means no URL was written yet.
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
