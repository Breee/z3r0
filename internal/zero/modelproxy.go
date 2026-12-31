package zero

import (
	"context"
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

// The model path (ADR 0105): the external LiteLLM. The sandbox gets one key
// of its own, limited to the workspace's models and to no MCP server, minted
// on the host and deleted with the sandbox.

func (s *Sandbox) modelKeyAlias() string { return legacyLabel(s.Name) }

// revokeModelKey deletes the sandbox's key at the external LiteLLM. Without a
// key on record it does nothing. The key is deleted by its value, which zero
// keeps in its state (ADR 0105).
func (s *Sandbox) revokeModelKey() error {
	if s.read("models.key") == "" {
		return nil
	}
	mp := litellmext.Proxy{Endpoint: s.LiteLLM, Dir: litellmext.DefaultDir(core.StateRoot()), Alias: s.modelKeyAlias(), Key: s.read(extKeyFile)}
	if err := mp.Revoke(s.Name); err != nil {
		return fmt.Errorf("model key of %s not revoked at %s: %w; check: zero auth status litellm", s.Name, s.LiteLLM, err)
	}
	os.Remove(s.path(extKeyFile))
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
	models := s.Models
	if s.ModelsAll {
		// the default: every model the user's sign-in lists, in the proxy's
		// order, resolved now into the exact names the key gets (ADR 0105)
		ids, err := mp.ListAll(context.Background())
		if err != nil {
			return nil, fmt.Errorf("models of %s: %w; check: zero auth status litellm", s.Name, err)
		}
		models = ids
		fmt.Fprintf(out, "models: all %d models the proxy lists for your sign-in (no models: in the workspace)\n", len(ids))
		if s.Model == "" {
			// opencode's own default is one of its free models, not one of this
			// proxy's, so zero names the first model the proxy lists (ADR 0105).
			s.Model = ids[0]
			fmt.Fprintf(out, "model: %s (the first the proxy lists; set model: in the workspace to choose)\n", ids[0])
		}
	}
	a, err := mp.Grant(s.Name, models)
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

// syncModels sets up the model path of a running sandbox through the external
// LiteLLM (config litellm, ADR 0105): sign-in checked, one narrow key minted,
// the key handed to opencode. It returns the models for the opencode config.
// Without models it takes the path away. Without litellm set, a workspace with
// models is refused with the command that sets it.
func (s *Sandbox) syncModels(out io.Writer) ([]core.Model, error) {
	var tools core.ToolProvider = mcpProvider{s}
	if len(s.Models) == 0 && !s.ModelsAll {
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
	if s.LiteLLM == "" {
		return nil, fmt.Errorf("%s has models but no LiteLLM: zero config set --global litellm https://YOUR-LITELLM, then zero auth login litellm --endpoint https://YOUR-LITELLM (ADR 0105)", s.Name)
	}
	if _, err := tools.Grant(s.Name); err != nil {
		return nil, err
	}
	lap("  tool token")
	// The user's own LiteLLMs are in the global config only (ADR 0072). The key
	// goes to each endpoint's base_url: a team endpoint the user has not approved
	// is a question first (ADR 0096).
	c, err := loadConfig()
	if err != nil {
		return nil, err
	}
	if err := s.endpointGate(c.Endpoints); err != nil {
		return nil, err
	}
	return s.syncExternalModels(out)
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
	// The rule names the host relay, never the endpoint (ADR 0105): the sandbox
	// has no route to a loopback endpoint, and holds no endpoint URL or CA.
	prefix, err := modelPrefix(s)
	if err != nil {
		return err
	}
	if err := s.rt().SetRule(s.Name, litellm.Rule, litellm.Policy(gateHost, llmPort, prefix, id, modelClients)); err != nil {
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
func (s *Sandbox) modelGrant() bool { return false }

// dropModelProvider takes the binding away; the rule that names it must be
// gone or the sandbox deleted.
func (s *Sandbox) dropModelProvider() error {
	if s.read("models.provider") == "" {
		return nil
	}
	s.rt().DetachCredential(s.Name, s.modelCredential()) // fails when the sandbox is gone
	s.rt().UnbindCredential(s.modelCredential())
	return os.Remove(s.path("models.provider"))
}

// modelClients are the programs in the sandbox that may reach the model proxy.
var modelClients = []string{opencode.Bin, copilot.Bin, claude.Bin, "/usr/bin/curl"}
