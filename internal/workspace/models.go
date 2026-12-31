package workspace

import (
	"fmt"
	"slices"

	"github.com/Breee/z3r0/internal/core"
)

// The model path (ADR 0105): with litellm set, a workspace's agents reach
// models only through the external LiteLLM. zero passes the model names
// unchanged to the proxy; the proxy decides which names exist and enforces the
// grant. zero checks only what could widen a key or cannot be a name.

// CheckModels validates litellm, endpoints and every workspace's model list.
func (c *Config) CheckModels() error {
	eps := map[string]bool{}
	for _, e := range c.Endpoints {
		if pr := e.Problem(); pr != "" {
			return fmt.Errorf("%s", pr)
		}
		if eps[e.Name] {
			return fmt.Errorf("endpoints: %s is listed twice", e.Name)
		}
		eps[e.Name] = true
	}
	for name, w := range c.Workspaces {
		if w == nil {
			continue
		}
		if len(w.Models) > 0 && c.LiteLLM == "" {
			return fmt.Errorf("workspace %q: models needs litellm: zero config set --global litellm URL (ADR 0105)", name)
		}
		seen := map[string]bool{}
		for _, m := range w.Models {
			if err := CheckModelName(m); err != nil {
				return fmt.Errorf("workspace %q: %w", name, err)
			}
			if seen[m] {
				return fmt.Errorf("workspace %q: model %q is listed twice", name, m)
			}
			seen[m] = true
		}
		if w.Model != "" && !slices.Contains(w.Models, w.Model) {
			return fmt.Errorf("workspace %q: model %q is not one of its models (%s)", name, w.Model, joinNames(w.Models))
		}
	}
	return nil
}

// CheckModelName refuses a name that is not a LiteLLM model name, and the
// values LiteLLM reads as a grant (core.LiteLLMSpecialModels) and "*". The
// same check runs at config check and at mint.
func CheckModelName(m string) error {
	if m == "" || !core.ModelNameRe.MatchString(m) {
		return fmt.Errorf("model %q: want the model name as the LiteLLM lists it, e.g. economy or ollama/llama3.2:3b", m)
	}
	if slices.Contains(core.LiteLLMSpecialModels, m) {
		return fmt.Errorf("model %q: LiteLLM reads that as a grant to all or no models; name the models one by one (zero refuses it, ADR 0105)", m)
	}
	return nil
}

func joinNames(s []string) string {
	out := ""
	for i, x := range s {
		if i > 0 {
			out += ", "
		}
		out += x
	}
	return out
}
