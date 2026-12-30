package zero

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/gate"
	"github.com/Breee/z3r0/internal/mcprelay"
	"github.com/Breee/z3r0/internal/policy"
	"github.com/Breee/z3r0/internal/workspace"
)

// The MCP relay (ADR 0098, #419) is a route on the push gate's listener: a
// sandbox calls /s/<gate key>/mcp/<server> through the host proxy and
// nothing else. The gate key names the sandbox, so the grants come from that
// sandbox's approved policy (policy.approved), the same record the approval
// gate writes. A removed sandbox, or a server the approved policy does not
// name, gets no answer.

const mcpPrefix = "mcp/"

// mcpTokenTimeout bounds the command that prints an MCP token (ADR 0099).
const mcpTokenTimeout = 30 * time.Second

// forgeServer is the name of the relay server zero grants for a workspace's
// forge tools. Its token is minted by zero for the workspace (ADR 0104) and
// kept in the sandbox's state dir on the host; it is never in the sandbox.
const forgeServer = "forge"

// forgeTokenEnv is the token_env of the forge server. CheckMCPServers needs a
// name there; the relay never reads it for forgeServer (mcpToken returns the
// minted token first), and if the minted token is missing the server fails
// closed rather than reading this variable.
const forgeTokenEnv = "ZERO_FORGE_MINTED_TOKEN"

// mintedToolToken is the token zero minted for the workspace's forge tools,
// read from the sandbox's state dir (relay.token, host only). Empty when none.
func mintedToolToken(state string) string {
	b, err := os.ReadFile(filepath.Join(state, "relay.token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// approvedMCPServers reads the MCP servers of the sandbox's approved policy.
// An unreadable record grants nothing (fail closed).
func approvedMCPServers(dir string) []core.MCPServer {
	b, err := os.ReadFile(filepath.Join(dir, "policy.approved"))
	if err != nil {
		return nil
	}
	p, err := policy.Parse(b)
	if err != nil {
		return nil
	}
	return p.MCPServers
}

// mcpToken is the token of one granted server on this machine. Sources, in
// order (ADR 0104, ADR 0098 amendment): the token zero minted for the
// workspace's tools (server forgeServer, read from the sandbox's state dir);
// a personal mcp_tokens.<name> command (ADR 0099); otherwise the variable
// token_env names. The command runs with no shell, under a timeout, at each
// request, so a rotated token needs no restart. A command that fails grants
// nothing.
func mcpToken(m core.MCPServer, minted string) (string, error) {
	if m.Name == forgeServer {
		// The minted token or nothing: the forge server never reads token_env
		// or a token command.
		if minted == "" {
			return "", fmt.Errorf("forge server: no token minted for this workspace; run: zero up")
		}
		return minted, nil
	}
	cmds := personalMCPTokens()
	c, ok := cmds[m.Name]
	if !ok {
		return os.Getenv(m.TokenEnv), nil
	}
	f := strings.Fields(c)
	if len(f) == 0 {
		return "", fmt.Errorf("mcp_tokens.%s is empty", m.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), mcpTokenTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, f[0], f[1:]...).Output()
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	line = strings.TrimSpace(line)
	if err != nil || line == "" {
		// Neither the command nor its output is shown: both can hold the token.
		return "", fmt.Errorf("mcp_tokens.%s: its command gave no token; run it by hand to see why", m.Name)
	}
	return line, nil
}

// personalMCPTokens reads mcp_tokens from local.yaml only, never the team
// config. A file that does not load grants no token (fail closed).
func personalMCPTokens() map[string]string {
	c, err := workspace.Load()
	if err != nil {
		return nil
	}
	return c.MCPTokens
}

// gateMCP answers one relay request for the sandbox gs. It is called by the
// gate after the key matched; rest is the path after the key (/mcp/<server>...).
func gateMCP(w http.ResponseWriter, r *http.Request, gs *gateSession, rest string) {
	name, _, _ := strings.Cut(strings.TrimPrefix(rest, "/"+mcpPrefix), "/")
	if !strings.HasPrefix(rest, "/"+mcpPrefix) || name == "" {
		http.NotFound(w, r)
		return
	}
	// The name comes from the request path: it is logged only once it matches
	// a granted server, so a request cannot write arbitrary text to the log.
	var granted []mcprelay.Server
	for _, m := range approvedMCPServers(gs.state) {
		if m.Name != name {
			continue
		}
		tok, err := mcpToken(m, mintedToolToken(gs.state))
		if err != nil {
			gateRecord(gs, gate.Update{Ref: "mcp/" + m.Name}, "deny", "host token not set")
			http.Error(w, "zero: mcp server "+m.Name+" has no token on the host: "+err.Error(), http.StatusForbidden)
			return
		}
		if tok == "" {
			gateRecord(gs, gate.Update{Ref: "mcp/" + m.Name}, "deny", "host token not set")
			http.Error(w, "zero: mcp server "+m.Name+" has no token on the host", http.StatusForbidden)
			return
		}
		granted = append(granted, mcprelay.Server{Name: m.Name, URL: m.URL, Tools: m.Tools, Token: tok})
	}
	if len(granted) == 0 {
		gateRecord(gs, gate.Update{Ref: "mcp/(not granted)"}, "deny", "mcp server not granted to this workspace")
		http.Error(w, "zero: mcp server is not granted to this workspace", http.StatusForbidden)
		return
	}
	// The relay sees the path as /mcp/<server>.
	r.URL.Path = "/mcp/" + name + strings.TrimPrefix(rest, "/"+mcpPrefix+name)
	mcprelay.New(granted).ServeHTTP(w, r)
}

// relayServers is the workspace's granted MCP servers as the sandbox sees
// them: a name and the relay URL. No upstream URL and no token.
func (s *Sandbox) relayServers() ([]core.ToolServer, error) {
	ms := approvedMCPServers(s.path())
	if len(ms) == 0 {
		return nil, nil
	}
	key, err := s.gateKey()
	if err != nil {
		return nil, err
	}
	var out []core.ToolServer
	for _, m := range ms {
		out = append(out, core.ToolServer{Name: m.Name, URL: "http://" + gateHost + ":" + strconv.Itoa(mcpPort) + "/s/" + key + "/" + mcpPrefix + m.Name})
	}
	return out, nil
}
