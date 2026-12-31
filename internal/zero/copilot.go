package zero

import (
	"encoding/json"
	"fmt"
	"os/exec"

	"github.com/Breee/z3r0/internal/agent/copilot"
	"github.com/Breee/z3r0/internal/agent/opencode"
	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/setup"
)

// copilotType describes the host's Copilot token as a sandbox credential
// (ADR 0029). The proxy swaps it in for requests to GitHub.
func copilotType() core.CredentialType {
	return core.CredentialType{
		ID:                    "zero-copilot",
		DisplayName:           "zero Copilot",
		Description:           "GitHub Copilot OAuth token for opencode",
		Category:              "inference",
		Name:                  "token",
		CredentialDescription: "GitHub OAuth token with Copilot access",
		Env:                   []string{copilot.Env},
		Auth:                  "bearer",
		Header:                "authorization",
		Hosts:                 []string{"api.githubcopilot.com"},
		Binaries:              []string{opencode.Bin},
	}
}

func (s *Sandbox) copilotProvider() string { return s.Name + "-copilot" }

// noModel is the line for a sandbox created without a model sign-in.
const noModel = "model: opencode on this computer had no GitHub Copilot sign-in when this sandbox was created; sign in: opencode auth login, then: zero rm && zero up"

// noModelLine is noModel, or the fix when install recorded no opencode at all:
// then a sign-in cannot help (#559).
func noModelLine() string {
	if p, err := setup.ReadPaths(opencodePathsFile); err == nil && p.CLI != "" && p.Opencode == "" {
		return "model: " + setup.NoOpencode + "; then: zero rm && zero up"
	}
	return noModel
}

// opencodePathsFile is the record install wrote (ADR 0107); tests replace it.
var opencodePathsFile = setup.PathsFile

// hostOpencode is the opencode binary install recorded, "" when install found
// none. zero-cp's service PATH is not the user's, so zero never looks it up.
func hostOpencode() (string, error) {
	p, err := setup.ReadPaths(opencodePathsFile)
	if err != nil {
		return "", fmt.Errorf("cannot read %s: %w; run: sudo zero install", opencodePathsFile, err)
	}
	if p.Opencode == "" && p.CLI == "" {
		return "", fmt.Errorf("not recorded by install; run: sudo zero install")
	}
	return p.Opencode, nil
}

// modelLogin is the doctor check: "" when opencode on this computer is
// connected to GitHub Copilot, else the problem with the command that fixes it.
func modelLogin() string {
	bin, err := hostOpencode()
	if err != nil {
		return err.Error()
	}
	if bin == "" {
		return setup.NoOpencode
	}
	// The output holds secrets: nothing of it goes into the message.
	out, err := exec.Command(bin, "auth", "export").Output()
	if err != nil {
		return "opencode auth export failed; check: opencode auth list"
	}
	if copilotToken(out) == "" {
		return "opencode on this computer has no GitHub Copilot sign-in: opencode auth login"
	}
	return ""
}

// hostCopilotToken returns the Copilot access of the opencode install recorded,
// or "" when there is none or it is not connected to Copilot. A recorded
// opencode that fails to export is an error: a silent "" would look like a
// missing sign-in (#559).
func hostCopilotToken() (string, error) {
	bin, err := hostOpencode()
	if err != nil {
		return "", err
	}
	if bin == "" {
		return "", nil
	}
	out, err := exec.Command(bin, "auth", "export").Output()
	if err != nil {
		return "", fmt.Errorf("opencode auth export failed (%s); check: opencode auth list", bin)
	}
	return copilotToken(out), nil
}

// copilotToken reads the token from the output of `opencode auth export`.
func copilotToken(out []byte) string {
	var creds []struct {
		IntegrationID string `json:"integrationID"`
		Active        bool   `json:"active"`
		Value         struct {
			Type   string `json:"type"`
			Access string `json:"access"`
		} `json:"value"`
	}
	if json.Unmarshal(out, &creds) != nil {
		return ""
	}
	for _, c := range creds {
		if c.IntegrationID == "github-copilot" && c.Active && c.Value.Type == "oauth" {
			return c.Value.Access
		}
	}
	return ""
}

// setupCopilot binds the host's Copilot token as a provider (ADR 0029). It
// returns the provider name, or "" when the host has no Copilot login.
func (s *Sandbox) setupCopilot() (string, error) {
	tok, err := hostCopilotToken()
	if err != nil {
		return "", err
	}
	if tok == "" {
		return "", nil
	}
	ct := copilotType()
	if err := s.rt().ImportCredentialType(ct); err != nil {
		return "", fmt.Errorf("import copilot profile: %w", err)
	}
	if err := s.rt().BindCredential(s.copilotProvider(), ct.ID, copilot.Env, tok); err != nil {
		return "", err
	}
	return s.copilotProvider(), s.write("copilot", "1", 0o600)
}

// importCopilotAuth registers the placeholder as opencode's Copilot credential
// inside the sandbox; opencode sends it as Bearer and the proxy substitutes it.
func (s *Sandbox) importCopilotAuth() error {
	script := `[ -n "$` + copilot.Env + `" ] || { echo "` + copilot.Env + ` not set in sandbox" >&2; exit 1; }; ` +
		// import skips an existing id; after a restart the stored placeholder is stale.
		`opencode auth logout github-copilot cred_zero0copilot0000000000 >/dev/null 2>&1; ` +
		`printf '[{"id":"cred_zero0copilot0000000000","integrationID":"github-copilot","label":"OAuth","active":true,` +
		`"value":{"type":"oauth","methodID":"device","refresh":"%s","access":"%s","expires":0}}]' ` +
		`"$` + copilot.Env + `" "$` + copilot.Env + `" | opencode auth import`
	if _, err := s.ssh(script); err != nil {
		return fmt.Errorf("import copilot credential: %w", err)
	}
	return nil
}

// usesProxy is whether the workspace's models come through the external
// LiteLLM: explicit models, or the default of every model the user's sign-in
// lists (ModelsAll). Every gate of the model path asks this, not len(Models).
func (s *Sandbox) usesProxy() bool { return len(s.Models) > 0 || s.ModelsAll }

// copilotAllowed is whether the host's Copilot token may be bound into this
// sandbox: only without litellm (ADR 0105). Models do not change it.
func (s *Sandbox) copilotAllowed() bool { return s.LiteLLM == "" }
