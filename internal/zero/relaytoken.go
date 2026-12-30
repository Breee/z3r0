package zero

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/forge/gitlab"
)

// The workspace's forge token for the relay (ADR 0104, ADR 0098 amendment).
// It is minted for the workspace's tools, kept in the sandbox's state dir on
// the host (relay.token, 0600), and read by mcpToken for the forge server only.
// It is made at zero up when the tool list or the token changed or less than
// renewBefore is left, and revoked at zero pause and zero rm. It is separate
// from the model-proxy tool token (mcpProvider, ADR 0055), which goes with the
// LiteLLM path.

// relayState keys, in the state dir. mcp.* names are the proxy path's; these
// are kept apart so the two paths can be removed independently.
var relayStateKeys = []string{"relay.id", "relay.label", "relay.token", "relay.tools", "relay.url", "relay.minted"}

// syncRelayToken makes the workspace's relay token match its forge tools:
// minted when missing, changed or ending soon; revoked when the workspace has
// no forge tools or no forge. It is idempotent.
func (s *Sandbox) syncRelayToken() error {
	f := s.forge()
	if f == nil || len(s.Tools) == 0 {
		return s.revokeRelayToken()
	}
	want, id := joinTools(s.Tools), s.read("relay.id")
	if id != "" && s.read("relay.tools") == want && s.read("relay.url") == f.ToolURL() && s.read("relay.token") != "" {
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
	oldName := s.label("relay")
	name, err := s.beginMint()
	if err != nil {
		return err
	}
	tok, err := f.Mint(name, s.forgePaths(), perms)
	if err != nil {
		return fmt.Errorf("token for the workspace's tools: %w", err)
	}
	// The token file appears whole or not at all, and the ID comes last.
	tmp := s.path("relay.token.new")
	err = os.WriteFile(tmp, []byte(tok.Secret), 0o600)
	if err == nil {
		err = os.Rename(tmp, s.path("relay.token"))
	}
	for _, kv := range [][2]string{{"relay.tools", want}, {"relay.url", f.ToolURL()}, {"relay.minted", time.Now().UTC().Format(time.RFC3339)}, {"relay.label", tok.Name}, {"relay.id", tok.ID}} {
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

// revokeRelayToken revokes the workspace's relay token and forgets it. Without
// a recorded forge it refuses: the token cannot be revoked and must be
// revoked on the forge by hand.
func (s *Sandbox) revokeRelayToken() error {
	id := s.read("relay.id")
	if id != "" {
		f := s.forge()
		if f == nil {
			return fmt.Errorf("relay token %s is not revoked, the forge is not recorded: revoke it on the forge", id)
		}
		if err := f.Revoke(id, s.label("relay")); err != nil {
			return err
		}
	}
	for _, n := range relayStateKeys {
		os.Remove(s.path(n))
	}
	return nil
}

func joinTools(t []string) string { return strings.Join(t, " ") }
