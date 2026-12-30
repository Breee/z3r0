package zero

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/forge/gitlab"
)

// The workspace's forge token for the relay (ADR 0104, ADR 0098 amendment).
// It is minted for the workspace's tools and kept in ONE record on the host,
// relay.json (mode 0600), which holds the token and the ID, label, tools and
// URL it was minted for. The record is written whole by temp file and rename,
// so a crash cannot pair a secret with another token's ID. mcpToken reads the
// token for the forge server only.
//
// It is made by create and zero up when the tool list or URL changed or less
// than renewBefore is left; upkeep in zero-cp renews it while the sandbox runs
// (ADR 0070 rules); it is revoked at zero pause and zero rm, and swept as an
// orphan like the other forge tokens. The model-proxy tool token (ADR 0055) is
// separate and goes with the LiteLLM path.

// relayRecord is relay.json. Token is the secret; it is never printed.
type relayRecord struct {
	ID     string    `json:"id"`
	Label  string    `json:"label"`
	Tools  string    `json:"tools"`
	URL    string    `json:"url"`
	Minted time.Time `json:"minted"`
	Token  string    `json:"token"`
}

const relayFile = "relay.json"

// readRelayRecord reads the record of the sandbox in state. A missing record
// is an error the caller treats as none.
func readRelayRecord(state string) (relayRecord, error) {
	var r relayRecord
	b, err := os.ReadFile(filepath.Join(state, relayFile))
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return r, fmt.Errorf("%s: %w", relayFile, err)
	}
	return r, nil
}

// writeRelayRecord replaces the record atomically: the new file is complete
// before it takes the old one's name, and the directory is synced after.
func (s *Sandbox) writeRelayRecord(r relayRecord) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tmp := s.path(relayFile + ".new")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if f, err := os.Open(tmp); err == nil {
		f.Sync()
		f.Close()
	}
	return os.Rename(tmp, s.path(relayFile))
}

// relayState is the record of the sandbox, or the zero value when none.
func (s *Sandbox) relayState() relayRecord {
	r, _ := readRelayRecord(s.State)
	return r
}

// createRelay is the relay step of create: it mints the token when the
// workspace has forge tools, so the first zero up works (ADR 0104).
func (s *Sandbox) createRelay() error { return s.syncRelayToken() }

// syncRelayToken makes the workspace's relay token match its forge tools:
// minted when missing, changed or ending soon; revoked when the workspace has
// no forge tools or no forge. It is idempotent.
func (s *Sandbox) syncRelayToken() error {
	f := s.forge()
	if f == nil || len(s.Tools) == 0 {
		return s.revokeRelayToken()
	}
	want := joinTools(s.Tools)
	cur := s.relayState()
	if cur.ID != "" && cur.Tools == want && cur.URL == f.ToolURL() && cur.Token != "" {
		toks, err := f.Tokens()
		if err != nil {
			return err
		}
		for _, t := range toks {
			if t.ID == cur.ID && time.Until(t.Expires) > renewBefore {
				return nil
			}
		}
	}
	perms, err := gitlab.ToolPermissions(s.Tools)
	if err != nil {
		return err
	}
	name, err := s.beginMint()
	if err != nil {
		return err
	}
	tok, err := f.Mint(name, s.forgePaths(), perms)
	if err != nil {
		return fmt.Errorf("token for the workspace's tools: %w", err)
	}
	rec := relayRecord{ID: tok.ID, Label: tok.Name, Tools: want, URL: f.ToolURL(), Minted: time.Now().UTC(), Token: tok.Secret}
	if err := s.writeRelayRecord(rec); err != nil {
		f.Revoke(tok.ID, tok.Name)
		return err
	}
	os.Remove(s.path("forge.minting"))
	if cur.ID != "" {
		return f.Revoke(cur.ID, s.relayLabelOf(cur))
	}
	return nil
}

// relayLabelOf is the name a recorded relay token was minted with.
func (s *Sandbox) relayLabelOf(r relayRecord) string {
	if r.Label != "" {
		return r.Label
	}
	return legacyLabel(s.Name)
}

// revokeRelayToken revokes the workspace's relay token and forgets it. Without
// a recorded forge it refuses: the token cannot be revoked and must be
// revoked on the forge by hand.
func (s *Sandbox) revokeRelayToken() error {
	cur := s.relayState()
	if cur.ID != "" {
		f := s.forge()
		if f == nil {
			return fmt.Errorf("relay token %s is not revoked, the forge is not recorded: revoke it on the forge", cur.ID)
		}
		if err := f.Revoke(cur.ID, s.relayLabelOf(cur)); err != nil {
			return err
		}
	}
	os.Remove(s.path(relayFile))
	os.Remove(s.path(relayFile + ".new"))
	return nil
}

func joinTools(t []string) string { return strings.Join(t, " ") }
