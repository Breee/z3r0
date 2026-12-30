package zero

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/workspace"
)

// writeMCPTokens puts an mcp_tokens block in the personal file (local.yaml),
// the only file the relay reads a token command from (ADR 0099).
func writeMCPTokens(t *testing.T, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(workspace.LocalPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(workspace.LocalPath(), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A personal token command supplies the token, and token_env is not read: the
// resolver returns the command's first line. (The HTTP path is not used here:
// the fixture upstream is TLS on loopback, which the relay client refuses.)
func TestRelayTokenFromPersonalCommand(t *testing.T) {
	relayFixture(t, []string{"get_project"})
	t.Setenv("ZERO_TEST_MCP_TOKEN", "ENV-SHOULD-NOT-BE-USED")
	writeMCPTokens(t, "mcp_tokens:\n  gitlab: echo CMD-TOKEN\n")
	got, err := mcpToken(core.MCPServer{Name: "gitlab", TokenEnv: "ZERO_TEST_MCP_TOKEN", Tools: []string{"get_project"}}, "")
	if err != nil || got != "CMD-TOKEN" {
		t.Errorf("mcpToken = %q, %v; want CMD-TOKEN", got, err)
	}
}

// With no token command, token_env is the source (the fallback).
func TestRelayTokenFallsBackToEnv(t *testing.T) {
	relayFixture(t, []string{"get_project"})
	writeMCPTokens(t, "")
	got, err := mcpToken(core.MCPServer{Name: "gitlab", TokenEnv: "ZERO_TEST_MCP_TOKEN"}, "")
	if err != nil || got != "HOST-SECRET" {
		t.Errorf("mcpToken = %q, %v; want the env token", got, err)
	}
}

// A token command that fails grants nothing, even when token_env is set.
func TestRelayTokenCommandFailsClosed(t *testing.T) {
	key, hits, _ := relayFixture(t, []string{"get_project"})
	writeMCPTokens(t, "mcp_tokens:\n  gitlab: \"false\"\n")
	if _, err := mcpToken(core.MCPServer{Name: "gitlab", TokenEnv: "ZERO_TEST_MCP_TOKEN"}, ""); err == nil {
		t.Error("failing command returned a token")
	}
	w := relayCall(key, "/mcp/gitlab", toolCall)
	if w.Code != http.StatusForbidden || len(*hits) != 0 {
		t.Errorf("failing command: status %d, upstream hits %d", w.Code, len(*hits))
	}
	if strings.Contains(w.Body.String(), "HOST-SECRET") {
		t.Errorf("answer leaks a token: %s", w.Body.String())
	}
}

// The team config never supplies a token command: an mcp_tokens block there
// is refused by the loader, so nothing runs on this machine from a team file.
func TestTeamMCPTokensRefused(t *testing.T) {
	setupConfig(t, "mcp_tokens:\n  gitlab: pass show X\nworkspaces:\n  app:\n    directories: [/src/app]\n", "")
	_, err := workspace.Load()
	if err == nil || !strings.Contains(err.Error(), "never in the team config") {
		t.Fatalf("team mcp_tokens: err = %v; want the refusal", err)
	}
}

// mcp_tokens.<name> is a global personal key: set in local.yaml, never printed,
// and never a team change.
func TestMCPTokenKeyIsPersonal(t *testing.T) {
	k, ok := find("mcp_tokens.gitlab")
	if !ok || k.level != levelGlobal {
		t.Fatalf("mcp_tokens.gitlab: found %v, level %v; want a global key", ok, k.level)
	}
	if _, ok := find("mcp_tokens.Bad_Name"); ok {
		t.Error("an invalid server name is accepted as a key")
	}
	if !isMCPToken("mcp_tokens.gitlab") {
		t.Error("mcp_tokens key not classed as a personal command")
	}
}

// The workspace's minted tool token is the token of the forge server, and of
// no other: a user's server of any other name never gets it (ADR 0104).
func TestRelayMintedTokenForForgeOnly(t *testing.T) {
	relayFixture(t, []string{"get_project"})
	writeMCPTokens(t, "")
	got, err := mcpToken(core.MCPServer{Name: forgeServer, TokenEnv: "ZERO_TEST_MCP_TOKEN"}, "MINTED")
	if err != nil || got != "MINTED" {
		t.Errorf("forge: mcpToken = %q, %v; want the minted token", got, err)
	}
	got, err = mcpToken(core.MCPServer{Name: "gitlab", TokenEnv: "ZERO_TEST_MCP_TOKEN"}, "MINTED")
	if err != nil || got != "HOST-SECRET" {
		t.Errorf("gitlab: mcpToken = %q, %v; want the env token, not the minted one", got, err)
	}
}

// The forge server never falls back: without a minted token it fails closed,
// even when token_env is set in the environment.
func TestRelayForgeWithoutMintedFailsClosed(t *testing.T) {
	relayFixture(t, []string{"get_project"})
	writeMCPTokens(t, "")
	got, err := mcpToken(core.MCPServer{Name: forgeServer, TokenEnv: "ZERO_TEST_MCP_TOKEN"}, "")
	if err == nil || got != "" {
		t.Errorf("mcpToken = %q, %v; want a refusal", got, err)
	}
}

// mintedToolToken reads the relay token from the state dir, trimmed; an
// absent file is no token.
func TestMintedToolTokenReadsStateDir(t *testing.T) {
	dir := t.TempDir()
	if got := mintedToolToken(dir); got != "" {
		t.Errorf("no file: %q", got)
	}
	os.WriteFile(filepath.Join(dir, "relay.token"), []byte("glpat-x\n"), 0o600)
	if got := mintedToolToken(dir); got != "glpat-x" {
		t.Errorf("file: %q", got)
	}
}
