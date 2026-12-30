package zero

import (
	"os"
	"strconv"

	"github.com/Breee/z3r0/internal/core"

	"github.com/Breee/z3r0/internal/agent/opencode"
)

// mcpRule is the sandbox's network rule for the MCP relay (ADR 0098): the
// gate's own endpoint, nothing else. It carries no credential: the relay
// holds the upstream tokens, and the gate key in the URL names the sandbox.
// Without it a sandbox cannot reach the gate at all, so an MCP-only workspace
// (no forge, no model) could never call a granted tool.
const mcpRule = "mcp-relay"

func mcpRulePolicy() map[string]any {
	return map[string]any{
		"name": mcpRule,
		"endpoints": []map[string]any{{
			"host": gateHost, "port": mcpPort, "protocol": "rest", "enforcement": "enforce",
			"access": "read-write",
		}},
		"binaries": []map[string]any{{"path": "/usr/bin/curl"}, {"path": opencode.Bin}},
	}
}

// syncMCPRule writes the relay's network rule when the approved policy grants
// an MCP server, and removes it when none is granted.
func (s *Sandbox) syncMCPRule() error {
	want := len(approvedMCPServers(s.State)) > 0
	// The marker records the port the rule was written for: a rule from before
	// the relay had its own port (#468) is rewritten.
	port := strconv.Itoa(mcpPort)
	have := core.FileExists(s.path("mcp.rule"))
	if want == have && (!want || s.read("mcp.rule") == port) {
		return nil
	}
	var spec map[string]any
	if want {
		spec = mcpRulePolicy()
	}
	if err := s.rt().SetRule(s.Name, mcpRule, spec); err != nil {
		return err
	}
	if want {
		return s.write("mcp.rule", port, 0o600)
	}
	return os.Remove(s.path("mcp.rule"))
}
