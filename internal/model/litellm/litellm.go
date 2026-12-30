package litellm

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Breee/z3r0/internal/core"
)

// KeyType describes the sandbox credential that carries a model proxy key
// (ADR 0049, PoC 20). The sandbox's models rule binds it to the proxy only.
func KeyType() core.CredentialType {
	return core.CredentialType{
		ID:                    "zero-model-key",
		DisplayName:           "zero model proxy key",
		Description:           "Key of one sandbox at zero's model proxy",
		Category:              "inference",
		Name:                  "key",
		CredentialDescription: "Model proxy key",
		Env:                   []string{KeyEnv},
		Auth:                  "bearer",
		Header:                "authorization",
	}
}

// OpencodeID is the provider name zero writes into opencode's config.
const OpencodeID = "llm"

const (
	Rule   = "models"
	KeyEnv = "LLM_API_KEY"
)

type Model struct {
	ID      string
	In, Out int
}

// KeyLeft says how long the key with this alias is still valid at the proxy
// and a sum of what it allows. No such key: zero time.
// keyState reads the answer of /key/list: the time left and what the one
// key allows. Zero time: no single usable key, or a key that is not as zero
// makes it (another owner, a team, or a permission zero never asks for).
// allowSum is one text for what a key allows, the same for every order.
// KeyAllows is the sum KeyLeft gives for a key made from this request.
// Models reads the model list a key sees. Wildcard entries are dropped,
// and so is every model the proxy marks with a mode opencode cannot chat with
// (embedding, image_generation, ...). A model without a mode is kept.
func Models(list []byte) ([]Model, error) {
	var v struct {
		Data []struct {
			ID   string `json:"id"`
			Mode string `json:"mode"`
			In   int    `json:"max_input_tokens"`
			Out  int    `json:"max_output_tokens"`
		} `json:"data"`
	}
	if err := json.Unmarshal(list, &v); err != nil {
		return nil, fmt.Errorf("model list not readable")
	}
	var ms []Model
	for _, d := range v.Data {
		if d.ID == "" || strings.Contains(d.ID, "*") {
			continue
		}
		if d.Mode != "" && d.Mode != "chat" && d.Mode != "responses" {
			continue
		}
		ms = append(ms, Model{d.ID, d.In, d.Out})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].ID < ms[j].ID })
	return ms, nil
}

// OpencodeProvider is the opencode provider entry for the proxy. opencode finds
// no model of the proxy by itself (PoC 21), so every model is written, with
// the proxy's limits where it reports them.
func OpencodeProvider(ms []core.Model, baseURL string) map[string]any {
	models := map[string]any{}
	for _, pm := range ms {
		m := map[string]any{"name": pm.ID}
		if pm.Context > 0 && pm.Output > 0 {
			m["limit"] = map[string]any{"context": pm.Context, "output": pm.Output}
		}
		if strings.Contains(pm.ID, "claude") {
			m["compatibility"] = map[string]any{"cacheFormat": "anthropic"}
		}
		models[pm.ID] = m
	}
	return map[string]any{
		"name":    "LLM",
		"env":     []string{KeyEnv},
		"package": "@opencode/ai/providers/openai-compatible",
		"settings": map[string]any{
			"baseURL": baseURL,
			"apiKey":  "{env:" + KeyEnv + "}",
		},
		"models": models,
	}
}

// RoutePaths are the paths a sandbox calls on the relay for the model routes:
// each entry of Routes with prefix in front (the sandbox's URL base, e.g.
// /s/<key>/llm). The relay and the egress rule both take their paths from here,
// so the two cannot drift apart. Each path is exact: no glob.
func RoutePaths(prefix string) []core.EgressRule {
	out := make([]core.EgressRule, 0, len(Routes))
	for _, r := range Routes {
		out = append(out, core.EgressRule{Method: r.Method, Path: prefix + r.Path, Query: r.Query})
	}
	return out
}

// Policy lets the sandbox's model clients reach the relay and binds the
// sandbox's key to it: the sandbox holds a placeholder, the real key is put
// in on the way to the relay and nowhere else (PoC 20). prefix is the path
// the sandbox calls the relay on (RoutePaths).
func Policy(host string, port int, prefix, provider string, binaries []string) map[string]any {
	var rules []map[string]any
	for _, r := range RoutePaths(prefix) {
		rules = append(rules, map[string]any{"allow": r.Matcher()})
	}
	var bins []map[string]any
	for _, b := range binaries {
		bins = append(bins, map[string]any{"path": b})
	}
	return map[string]any{
		"name": Rule,
		"endpoints": []map[string]any{{
			"host": host, "port": port, "protocol": "rest", "enforcement": "enforce",
			"credential_binding": map[string]any{"provider": provider},
			"rules":              rules,
		}},
		"binaries": bins,
	}
}

// Routes is all of the proxy a sandbox may call: the model list and the
// calls that ask a model. The key is one of the proxy's admin user, so every
// other path (keys, users, credentials, MCP servers) is closed here, outside
// the sandbox.
var Routes = []core.EgressRule{
	{Method: "GET", Path: "/v1/models"},
	{Method: "POST", Path: "/v1/chat/completions"},
	{Method: "POST", Path: "/v1/responses"},
	{Method: "POST", Path: "/v1/messages"},
	{Method: "POST", Path: "/v1/messages/count_tokens"},
	{Method: "POST", Path: "/v1/embeddings"},
	{Method: "POST", Path: "/mcp"},
}

// ApprovedEndpoints returns the endpoints of eps that the user approved: one
// approved entry with the same name, base_url and allow_http. An endpoint
// that is new, or whose base_url changed since the approval, is refused with
// its name and no key: the key goes to base_url, so a team change of it is a
// question (ADR 0096). Removing an endpoint needs nothing.
func ApprovedEndpoints(eps, approved []core.Endpoint) ([]core.Endpoint, error) {
	var ok []core.Endpoint
	var refused []string
	for _, e := range eps {
		found := false
		for _, a := range approved {
			if a == e {
				found = true
				break
			}
		}
		if found {
			ok = append(ok, e)
		} else {
			refused = append(refused, e.Name+" "+e.BaseURL)
		}
	}
	if len(refused) > 0 {
		return ok, fmt.Errorf("endpoints not approved: %s; their key would go to that address: zero config edit, or zero up to answer the question", strings.Join(refused, ", "))
	}
	return ok, nil
}

// CoreModels gives the models of the external LiteLLM in the form every part knows.
func CoreModels(ms []Model) []core.Model {
	var out []core.Model
	for _, m := range ms {
		out = append(out, core.Model{ID: m.ID, Name: m.ID, Context: m.In, Output: m.Out})
	}
	return out
}
