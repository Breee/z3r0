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

// MCPServerNameOK reports whether s is a server name zero accepts (a path
// segment, lowercase, unique in the policy).
func MCPServerNameOK(s string) bool { return mcpNameRe.MatchString(s) }

// CheckMCPServers refuses a server the relay could not serve safely: a name
// that is not a path segment, a URL that is not plain https, an env name
// that is not a variable name, or a tool name with other characters.
func CheckMCPServers(servers []MCPServer) error {
	seen := map[string]bool{}
	for _, s := range servers {
		if !mcpNameRe.MatchString(s.Name) || seen[s.Name] {
			return fmt.Errorf("mcp_servers: name %q: use a unique lowercase name (a-z, 0-9, -)", s.Name)
		}
		seen[s.Name] = true
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || !mcpHostRe.MatchString(u.Host) {
			return fmt.Errorf("mcp_servers %s: url %q must be a plain https URL", s.Name, s.URL)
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
