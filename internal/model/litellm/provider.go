package litellm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// keyRenewBefore is how much life a key must have left to be kept.
const keyRenewBefore = 12 * time.Hour

// Proxy is the LiteLLM model proxy as a core.ModelProvider.
//
// Grant takes the workspace's tools and the state of its sandbox from the
// fields: the interface has no place for them.
type Proxy struct {
	Providers []string          // model providers the proxy serves
	KeyCmds   map[string]string // provider -> command that prints its key
	Alias     string            // name of the workspace's key at the proxy
	ToolEntry string            // the workspace's tool entry at the proxy, or ""
	Tools     []string          // tools the key may call through ToolEntry
	Renew     bool              // make a new key even if the old one would do
	HadKey    bool              // a key was made before: its deletion must work
	Endpoints []core.Endpoint   // the user's own LiteLLMs (ADR 0072)
}

var _ core.ModelProvider = Proxy{}

func (Proxy) Name() string { return "litellm" }

func (p Proxy) Check() []core.Check {
	cs := []core.Check{
		{Name: "AI model service: container tool", Problem: ComposeProblem()},
		{Name: "AI model service: sign-in", Problem: Login()},
	}
	if len(p.KeyCmds) > 0 {
		cs = append(cs, core.Check{Name: "AI model service: provider keys", Problem: ProviderKeysProblem(p.KeyCmds)})
	}
	if len(p.Endpoints) > 0 {
		cs = append(cs, core.Check{Name: "AI model service: own endpoints", Problem: EndpointsProblem(p.Endpoints, p.KeyCmds)})
	}
	return cs
}

func (p Proxy) Ensure(out io.Writer) error { return Start(out, p.Providers, p.KeyCmds, p.Endpoints) }

// Grant returns the access of one workspace. The secret is empty when the
// key the workspace already has was kept.
func (p Proxy) Grant(ws string, models []string) (core.ModelAccess, error) {
	a := core.ModelAccess{
		Credential: core.Credential{Env: KeyEnv},
		BaseURL:    fmt.Sprintf("http://%s:%d", core.SandboxHost, Port),
		API:        "openai",
	}
	models, err := p.expand(models)
	if err != nil {
		return a, err
	}
	var ms []Model
	if !p.Renew && p.keep(models) {
		list, err := API("", "GET", "/v1/models", nil)
		if err != nil {
			return a, err
		}
		all, err := Models(list)
		if err != nil {
			return a, err
		}
		for _, m := range all {
			if core.ModelListed(m.ID, models) {
				ms = append(ms, m)
			}
		}
	} else {
		if _, err := API("", "POST", "/key/delete", map[string]any{"key_aliases": []string{p.Alias}}); err != nil && p.HadKey {
			return a, err
		}
		b, err := API("", "POST", "/key/generate", KeyRequest(p.Alias, models, p.ToolEntry, p.Tools))
		if err != nil {
			return a, err
		}
		var k struct {
			Key string `json:"key"`
		}
		if err := json.Unmarshal(b, &k); err != nil || k.Key == "" {
			return a, errors.New("model proxy: no key in the answer")
		}
		a.Credential.Secret = k.Key
		list, err := API(k.Key, "GET", "/v1/models", nil)
		if err != nil {
			return a, err
		}
		if ms, err = Models(list); err != nil {
			return a, err
		}
	}
	a.Models = CoreModels(ms)
	for _, n := range NotConnected(Conns()) {
		a.Warnings = append(a.Warnings, fmt.Sprintf("%s is not connected, no answer will come; connect it in the proxy's UI: %s/ui/ (user admin, password in %s), Models + Endpoints, LLM Credentials, Connect", n, URL(), filepath.Join(PartsDir(), "models.key")))
	}
	return a, nil
}

// expand puts the models the proxy has of an endpoint in place of
// "<endpoint>/*": a key's wildcard lists nothing (PoC 46, ADR 0072).
func (p Proxy) expand(models []string) ([]string, error) {
	var out []string
	var all []Model
	for _, m := range models {
		prov, rest, _ := strings.Cut(m, "/")
		if rest != "*" || !slices.ContainsFunc(p.Endpoints, func(e core.Endpoint) bool { return e.Name == prov }) {
			out = append(out, m)
			continue
		}
		if all == nil {
			list, err := API("", "GET", "/v1/models", nil)
			if err != nil {
				return nil, err
			}
			if all, err = Models(list); err != nil {
				return nil, err
			}
		}
		n := len(out)
		for _, x := range all {
			if strings.HasPrefix(x.ID, prov+"/") && !slices.Contains(out, x.ID) {
				out = append(out, x.ID)
			}
		}
		// A key with no models may use every model: never mint that.
		if len(out) == n {
			return nil, fmt.Errorf("model proxy: endpoint %s has no models; check: zero doctor", prov)
		}
	}
	return out, nil
}

func (p Proxy) keep(models []string) bool {
	left, allows, err := KeyLeft(p.Alias)
	return err == nil && keepKey(left, allows, KeyAllows(models, p.ToolEntry, p.Tools))
}

// keepKey reports whether a key with this much life left and these rights
// is the key zero would make now.
func keepKey(left time.Duration, allows, want string) bool {
	return left > keyRenewBefore && allows == want
}

func (p Proxy) Revoke(ws string) error {
	_, err := API("", "POST", "/key/delete", map[string]any{"key_aliases": []string{p.Alias}})
	return err
}

// CoreModels gives the proxy's models in the form every part knows.
func CoreModels(ms []Model) []core.Model {
	var out []core.Model
	for _, m := range ms {
		out = append(out, core.Model{ID: m.ID, Name: m.ID, Context: m.In, Output: m.Out})
	}
	return out
}
