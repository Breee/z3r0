package zero

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strconv"
	"strings"

	"github.com/Breee/z3r0/internal/agent/claude"
	"github.com/Breee/z3r0/internal/agent/copilot"
	"github.com/Breee/z3r0/internal/agent/opencode"
	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellm"
	"github.com/Breee/z3r0/internal/model/litellmext"
)

// The model proxy (ADR 0049, #162): LiteLLM in a container next to the
// sandbox. It holds the provider logins; a sandbox gets a key of its own
// that is limited to the workspace's models and to no MCP server.

func (s *Sandbox) modelKeyAlias() string { return legacyLabel(s.Name) }

// revokeModelKey deletes the sandbox's key at the proxy. Without a key on
// record it does nothing. With an external LiteLLM the key is deleted by its
// value, which zero keeps in its state (ADR 0105).
func (s *Sandbox) revokeModelKey() error {
	if s.read("models.key") == "" {
		return nil
	}
	if s.LiteLLM != "" {
		mp := litellmext.Proxy{Endpoint: s.LiteLLM, Dir: litellmext.DefaultDir(core.StateRoot()), Alias: s.modelKeyAlias(), Key: s.read(extKeyFile)}
		if err := mp.Revoke(s.Name); err != nil {
			return fmt.Errorf("model key of %s not revoked at %s: %w; check: zero auth status litellm", s.Name, s.LiteLLM, err)
		}
		os.Remove(s.path(extKeyFile))
		return os.Remove(s.path("models.key"))
	}
	var mp core.ModelProvider = litellm.Proxy{Alias: s.modelKeyAlias()}
	if err := mp.Revoke(s.Name); err != nil {
		return fmt.Errorf("model key of %s not revoked: %w", s.Name, err)
	}
	return os.Remove(s.path("models.key"))
}

// extKeyFile holds the external key for deletion. It is not tokenSecret:
// zero-cp serves that file to the sandbox's supervisor (ADR 0068), and the
// external key must never be served that way.
const extKeyFile = "models.external-key"

// syncExternalModels is the model path through an external LiteLLM (ADR
// 0105): sign-in checked, one key minted for the workspace with its models,
// the key handed to the sandbox the way the bundled proxy's key is. The key
// is kept in zero's state so that zero rm can delete it at the proxy.
func (s *Sandbox) syncExternalModels(out io.Writer) ([]core.Model, error) {
	dir := litellmext.DefaultDir(core.StateRoot())
	mp := litellmext.Proxy{Endpoint: s.LiteLLM, Dir: dir, Alias: s.modelKeyAlias()}
	if err := mp.Ensure(out); err != nil {
		return nil, err
	}
	// A key minted earlier is deleted first, so that one workspace has one key.
	if old := s.read(extKeyFile); old != "" {
		if err := (litellmext.Proxy{Endpoint: s.LiteLLM, Dir: dir, Alias: s.modelKeyAlias(), Key: old}).Revoke(s.Name); err != nil {
			return nil, fmt.Errorf("old model key of %s not revoked at %s: %w", s.Name, s.LiteLLM, err)
		}
	}
	a, err := mp.Grant(s.Name, s.Models)
	if err != nil {
		return nil, fmt.Errorf("model key of %s not minted at %s: %w; check: zero auth status litellm", s.Name, s.LiteLLM, err)
	}
	// The marker goes first: a key without a marker could never be revoked.
	if err := s.write("models.key", "1", 0o600); err != nil {
		return nil, err
	}
	if err := s.write(extKeyFile, a.Credential.Secret, 0o600); err != nil {
		return nil, err
	}
	if err := s.bindModelKey(a.Credential.Secret); err != nil {
		return nil, err
	}
	env := a.Credential.Env
	if _, err := s.ssh(`[ -n "$` + env + `" ] && opencode service set env ` + env + ` "$` + env + `" >/dev/null && opencode service restart >/dev/null`); err != nil {
		return nil, fmt.Errorf("model key not handed to opencode in %s: %w; check: zero logs, then zero up", s.Name, err)
	}
	s.modelNotes(out, core.ModelAccess{Models: a.Models})
	return a.Models, nil
}

// syncModels sets up the model path of a running sandbox: proxy up, a fresh
// key, the egress rule, the key in opencode's service. It returns the models
// for the opencode config. Without models it takes the path away.
func (s *Sandbox) syncModels(out io.Writer, providers []string) ([]core.Model, error) {
	if s.LiteLLM != "" && len(s.Models) > 0 {
		if _, err := (mcpProvider{s}).Grant(s.Name); err != nil {
			return nil, err
		}
		return s.syncExternalModels(out)
	}
	var tools core.ToolProvider = mcpProvider{s}
	if len(s.Models) == 0 {
		if err := tools.Revoke(s.Name); err != nil {
			return nil, err
		}
		if s.read("models.key") == "" && s.read("models.provider") == "" {
			return nil, nil
		}
		if err := s.revokeModelKey(); err != nil {
			return nil, err
		}
		if err := s.rt().SetRule(s.Name, litellm.Rule, nil); err != nil {
			return nil, err
		}
		if err := s.dropModelProvider(); err != nil {
			return nil, err
		}
		_, err := s.ssh("opencode service unset env " + litellm.KeyEnv + " && opencode service restart")
		return nil, err
	}
	if _, err := tools.Grant(s.Name); err != nil {
		return nil, err
	}
	lap("  tool token")
	mp := litellm.Proxy{Providers: providers, KeyCmds: s.ProviderKeys, Alias: s.modelKeyAlias(), Tools: s.Tools, HadKey: s.read("models.key") != ""}
	// The user's own LiteLLMs are in the global config only (ADR 0072).
	if c, err := loadConfig(); err == nil {
		mp.Endpoints = c.Endpoints
	} else {
		return nil, err
	}
	if s.read("mcp.id") != "" {
		mp.ToolEntry = litellm.MCPName(s.Name)
	}
	// The key goes to each endpoint's base_url: a team endpoint the user has
	// not approved is a question first (ADR 0096), before the proxy starts.
	if err := s.endpointGate(mp.Endpoints); err != nil {
		return nil, err
	}
	if err := mp.Ensure(out); err != nil {
		return nil, err
	}
	lap("  proxy up")
	// A sandbox that used the Copilot CLI before the workspace got models
	// still has the rule to GitHub's model host: it goes.
	if core.FileExists(s.path("copilot-cli.rule")) {
		if err := s.rt().SetRule(s.Name, copilot.Rule, nil); err != nil {
			return nil, err
		}
		os.Remove(s.path("copilot-cli.rule"))
	}
	// Nothing changed: the key stays, and with it the sandbox's credential
	// and opencode's service. A sandbox made or started in this run, or one
	// whose credential is not there, is set up again.
	mp.Renew = s.fresh || !mp.HadKey || s.read("models.provider") == "" || s.rt().CredentialReady(s.Name, s.modelCredential()) != nil
	// The way the key reaches the proxy changed (identity part switched on
	// or off), or zero does not hold the key it must hand out: a new key.
	grant := s.modelGrant()
	if grant != (s.read("models.grant") != "") || grant && s.read(tokenSecret) == "" {
		mp.Renew = true
	}
	var provider core.ModelProvider = mp
	a, err := provider.Grant(s.Name, s.Models)
	if err != nil {
		// A key made before the failure is recorded, so that zero rm and
		// the next zero up remove it at the proxy.
		if a.Credential.Secret != "" {
			_ = s.write("models.key", "1", 0o600)
		}
		return nil, err
	}
	s.keptKey = a.Credential.Secret == ""
	if s.keptKey {
		s.modelNotes(out, a)
		lap("  key kept")
		return a.Models, nil
	}
	if err := s.write("models.key", "1", 0o600); err != nil {
		return nil, err
	}
	lap("  key renewed")
	if err := s.bindModelKey(a.Credential.Secret); err != nil {
		return nil, err
	}
	// A new session has the placeholder in its environment; that is what
	// opencode's service keeps, not the key.
	lap("  key bound")
	env := a.Credential.Env
	set := `[ -n "$` + env + `" ] && opencode service set env ` + env + ` "$` + env + `"`
	if grant {
		// No key and no placeholder in the sandbox: the clients send this
		// word, the supervisor replaces it with the granted key.
		set = `opencode service set env ` + env + ` ` + modelGrantWord
	}
	if _, err := s.ssh(set + ` >/dev/null && opencode service restart >/dev/null`); err != nil {
		return nil, fmt.Errorf("model proxy key not handed to opencode in %s: %w; check: zero logs, then zero up", s.Name, err)
	}
	lap("  service restart")
	s.modelNotes(out, a)
	return a.Models, nil
}

func (s *Sandbox) modelNotes(out io.Writer, a core.ModelAccess) {
	fmt.Fprintf(out, "models: %d through the model proxy (%s)\n", len(a.Models), strings.Join(s.Models, ", "))
	for _, w := range a.Warnings {
		fmt.Fprintf(out, "models: %s\n", w)
	}
}

func (s *Sandbox) modelCredential() string { return s.Name + "-models" }

// bindModelKey puts the key outside the sandbox. Order (PoC 20): binding,
// attach, rule that names it, then wait until the sandbox has it. A binding
// from an earlier run only gets the new key.
func (s *Sandbox) bindModelKey(key string) error {
	id := s.modelCredential()
	if s.modelGrant() {
		return s.bindModelGrant(id, key)
	}
	if s.read("models.grant") != "" {
		s.rt().DetachCredential(s.Name, id)
		s.rt().UnbindCredential(id)
		for _, f := range []string{"models.provider", "models.grant", tokenSecret} {
			os.Remove(s.path(f))
		}
	}
	if s.read("models.provider") == "" || s.rt().RotateCredential(id, litellm.KeyEnv, key) != nil {
		if err := s.rt().SetRule(s.Name, litellm.Rule, nil); err != nil {
			return err
		}
		s.rt().DetachCredential(s.Name, id) // not attached on a first run
		kt := litellm.KeyType()
		if err := s.rt().ImportCredentialType(kt); err != nil {
			return err
		}
		if err := s.rt().BindCredential(id, kt.ID, litellm.KeyEnv, key); err != nil {
			return err
		}
		if err := s.rt().AttachCredential(s.Name, id); err != nil {
			return err
		}
		if err := s.write("models.provider", id, 0o600); err != nil {
			return err
		}
	}
	host, port, err := s.endpointHostPort()
	if err != nil {
		return err
	}
	if err := s.rt().SetRule(s.Name, litellm.Rule, litellm.Policy(host, port, id, modelClients)); err != nil {
		return err
	}
	return s.rt().CredentialReady(s.Name, id)
}

// endpointHostPort is the host and port of the external LiteLLM: the sandbox
// may reach it on these and nothing else (ADR 0105).
func (s *Sandbox) endpointHostPort() (string, int, error) {
	u, err := url.Parse(s.LiteLLM)
	if err != nil || u.Hostname() == "" {
		return "", 0, fmt.Errorf("litellm %q is not a URL", s.LiteLLM)
	}
	port := 443
	if u.Port() != "" {
		if port, err = strconv.Atoi(u.Port()); err != nil {
			return "", 0, fmt.Errorf("litellm %q: bad port", s.LiteLLM)
		}
	}
	return u.Hostname(), port, nil
}

// modelGrantWord stands where a client wants a key when the key is granted
// to the sandbox's identity; it is no secret.
const modelGrantWord = "zero-identity"

// modelGrant reports whether the model proxy key is granted per request to
// the sandbox's identity (ADR 0068) instead of being stored at the runtime.
func (s *Sandbox) modelGrant() bool { return identityOn() && !isVM(s.gw) }

// modelKeyEnv is put in front of a client's script: with the grant no
// session has the key variable, and the clients refuse to start without it.
func (s *Sandbox) modelKeyEnv() string {
	if s.modelGrant() {
		return "export " + litellm.KeyEnv + "=" + modelGrantWord + "\n"
	}
	return ""
}

// bindModelGrant keeps the key in zero's state, where zero-cp's token
// endpoint reads it, and gives the sandbox a credential that holds nothing
// (PoC 42). The credential's type carries the proxy's address and routes, so
// the sandbox needs no rule of its own.
func (s *Sandbox) bindModelGrant(id, key string) error {
	if err := s.write(tokenSecret, key, 0o600); err != nil {
		return err
	}
	if s.read("models.grant") != "" && s.read("models.provider") != "" && s.rt().CredentialReady(s.Name, id) == nil {
		return nil
	}
	if err := s.rt().SetRule(s.Name, litellm.Rule, nil); err != nil {
		return err
	}
	s.rt().DetachCredential(s.Name, id) // not attached on a first run
	gt := litellm.GrantType(tokenURL(), tokenAudience, modelClients)
	if err := s.rt().ImportCredentialType(gt); err != nil {
		return err
	}
	if err := s.rt().BindGrant(id, gt.ID); err != nil {
		return err
	}
	if err := s.rt().AttachCredential(s.Name, id); err != nil {
		return err
	}
	if err := s.write("models.provider", id, 0o600); err != nil {
		return err
	}
	if err := s.write("models.grant", "1", 0o600); err != nil {
		return err
	}
	return s.rt().CredentialReady(s.Name, id)
}

// dropModelProvider takes the binding away; the rule that names it must be
// gone or the sandbox deleted.
func (s *Sandbox) dropModelProvider() error {
	if s.read("models.provider") == "" {
		return nil
	}
	s.rt().DetachCredential(s.Name, s.modelCredential()) // fails when the sandbox is gone
	s.rt().UnbindCredential(s.modelCredential())
	os.Remove(s.path("models.grant"))
	os.Remove(s.path(tokenSecret))
	return os.Remove(s.path("models.provider"))
}

// modelClients are the programs in the sandbox that may reach the model proxy.
var modelClients = []string{opencode.Bin, copilot.Bin, claude.Bin, "/usr/bin/curl"}
