package zero

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/mcpauth"
)

// gitlabLogin is `zero auth ... gitlab`: the glab sign-in (ADR 0038) and the
// MCP sign-in (ADR 0110). Two tokens, kept apart: the relay only ever uses the
// MCP one (through `zero auth token`), never glab's.
type gitlabLogin struct {
	forge gitlab.Forge
	in    io.Reader
}

var _ core.Login = gitlabLogin{}

func (g gitlabLogin) Name() string   { return "gitlab" }
func (g gitlabLogin) Target() string { return g.forge.HostName }

// Status is nil when both sign-ins work. The message names what is missing.
func (g gitlabLogin) Status() error {
	var probs []string
	if err := g.forge.Status(); err != nil {
		probs = append(probs, "forge: "+err.Error())
	}
	if err := mcpauth.Status(g.forge.HostName); err != nil {
		probs = append(probs, "MCP: "+err.Error())
	}
	if len(probs) == 0 {
		return nil
	}
	return fmt.Errorf("%s; sign in: zero auth login gitlab --hostname %s", strings.Join(probs, "; "), g.forge.HostName)
}

// Login runs glab's login first (skipped when already signed in), then the MCP
// OAuth sign-in. If MCP fails the forge sign-in stays, and the error says so
// and names the command that finishes it.
func (g gitlabLogin) Login(out io.Writer) error {
	if err := g.forge.Status(); err != nil {
		if err := g.forge.Login(out); err != nil {
			return fmt.Errorf("forge sign-in (glab) failed: %w", err)
		}
	} else {
		fmt.Fprintf(out, "forge: already signed in to %s (glab), skipped\n", g.forge.HostName)
	}
	c, err := mcpauth.New(g.forge.HostName)
	if err != nil {
		return partialMCP(g.forge.HostName, err)
	}
	fmt.Fprintln(out, "warning: the MCP sign-in gets a token with the user's full rights on this host (scope mcp); zero uses it read-only, the host does not enforce that")
	if _, err := c.Login(context.Background(), "", g.in, out); err != nil {
		return partialMCP(g.forge.HostName, err)
	}
	return nil
}

// partialMCP is the message when the forge sign-in worked and MCP did not.
func partialMCP(host string, err error) error {
	return fmt.Errorf("forge sign-in is done, but the MCP sign-in failed: %w; retry the MCP part: zero auth login gitlab --hostname %s", err, host)
}

// Logout removes both sign-ins. A failure of one is reported; the other still runs.
func (g gitlabLogin) Logout() error {
	ferr := g.forge.Logout()
	var merr error
	if c, err := mcpauth.New(g.forge.HostName); err != nil {
		merr = err
	} else {
		merr = c.Logout(context.Background())
	}
	if ferr != nil {
		return fmt.Errorf("forge sign-out (glab): %w", ferr)
	}
	return merr
}

// Plaintext is true when glab keeps its token in a file; the MCP token never is.
func (g gitlabLogin) Plaintext() bool { return g.forge.PlaintextLogin() }

// GitLabMCPToken is `zero auth token`: a fresh MCP access token for one host,
// printed on stdout for the mcp_tokens hook (ADR 0099). The refresh runs under
// the cross-process lock and stores the rotated token before it prints.
func GitLabMCPToken(out io.Writer, host string) error {
	if host == "" {
		host = gitlab.Com
	}
	if !validHost(host) {
		return fmt.Errorf("zero auth token: %q is not a host name; use --hostname HOST", host)
	}
	c, err := mcpauth.New(host)
	if err != nil {
		return err
	}
	tok, err := c.Access(context.Background(), core.StateRoot()+"/mcp")
	if err != nil {
		return fmt.Errorf("zero auth token: %w", err)
	}
	fmt.Fprintln(out, tok)
	return nil
}
