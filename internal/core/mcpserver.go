package core

import (
	"fmt"
	"net/url"
	"regexp"
)

// MCPServer is one remote MCP server behind zero's relay. TokenEnv names the
// host environment variable that holds the server's token (never the token).
// Tools is the explicit list of tools the sandbox may call; empty grants none.
type MCPServer struct {
	Name     string   `yaml:"name"`
	URL      string   `yaml:"url"`
	TokenEnv string   `yaml:"token_env"`
	Tools    []string `yaml:"tools"`
}

var (
	mcpNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	mcpEnvRe  = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)
	mcpToolRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	mcpHostRe = regexp.MustCompile(`^[A-Za-z0-9.-]+(:[0-9]+)?$`)
)

// mcpSchemeOK: https always; http only to a loopback name (ADR 0101). The
// upstream then runs on the same machine as zero, and its token never leaves it.
func mcpSchemeOK(u *url.URL) bool {
	switch u.Scheme {
	case "https":
		return true
	case "http":
		return u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"
	}
	return false
}

// MCPServerNameOK reports whether s is a server name zero accepts (a path
// segment, lowercase, unique in the policy).
func MCPServerNameOK(s string) bool { return mcpNameRe.MatchString(s) }

// ForgeMCPServer is the name zero gives the relay server for a workspace's
// forge tools (ADR 0104). zero adds that server itself, with a token only zero
// holds; no user config may name it, so a user URL never receives that token.
const ForgeMCPServer = "forge"

// CheckMCPServers refuses a server the relay could not serve safely: a name
// that is not a path segment, a URL that is not plain https (or plain http to
// a loopback host, ADR 0101), an env name that is not a variable name, or a
// tool name with other characters.
func CheckMCPServers(servers []MCPServer) error {
	seen := map[string]bool{}
	for _, s := range servers {
		if s.Name == ForgeMCPServer {
			return fmt.Errorf("mcp_servers: name %q is reserved for the workspace's forge tools (ADR 0104); choose another name", s.Name)
		}
		if !mcpNameRe.MatchString(s.Name) || seen[s.Name] {
			return fmt.Errorf("mcp_servers: name %q: use a unique lowercase name (a-z, 0-9, -)", s.Name)
		}
		seen[s.Name] = true
		u, err := url.Parse(s.URL)
		if err != nil || !mcpSchemeOK(u) || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !mcpHostRe.MatchString(u.Host) {
			return fmt.Errorf("mcp_servers %s: url %q must be https, or http to 127.0.0.1 or localhost (ADR 0101)", s.Name, s.URL)
		}
		if !mcpEnvRe.MatchString(s.TokenEnv) {
			return fmt.Errorf("mcp_servers %s: token_env %q must name an environment variable", s.Name, s.TokenEnv)
		}
		if len(s.Tools) == 0 {
			return fmt.Errorf("mcp_servers %s: tools is empty; list the tools the sandbox may call", s.Name)
		}
		for _, t := range s.Tools {
			if !mcpToolRe.MatchString(t) {
				return fmt.Errorf("mcp_servers %s: tool %q is not a tool name", s.Name, t)
			}
		}
	}
	return nil
}
