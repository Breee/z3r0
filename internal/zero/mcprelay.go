package zero

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/gate"
	"github.com/Breee/z3r0/internal/mcprelay"
	"github.com/Breee/z3r0/internal/policy"
)

// The MCP relay (ADR 0098, #419) is a route on the push gate's listener: a
// sandbox calls /s/<gate key>/mcp/<server> through the host proxy and
// nothing else. The gate key names the sandbox, so the grants come from that
// sandbox's approved policy (policy.approved), the same record the approval
// gate writes. A removed sandbox, or a server the approved policy does not
// name, gets no answer.

const mcpPrefix = "mcp/"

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
		tok := os.Getenv(m.TokenEnv)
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
		out = append(out, core.ToolServer{Name: m.Name, URL: "http://" + gateHost + ":" + strconv.Itoa(gatePort) + "/s/" + key + "/" + mcpPrefix + m.Name})
	}
	return out, nil
}
