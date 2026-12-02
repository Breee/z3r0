package workspace

import (
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

func TestCheckModelsEndpoints(t *testing.T) {
	ok := func() *Config {
		return &Config{Parts: Parts{Models: PartLiteLLM},
			Endpoints:    []core.Endpoint{{Name: "mine", BaseURL: "https://llm.example.org"}},
			ProviderKeys: map[string]string{"mine": "pass show mine"},
			Workspaces:   map[string]*Workspace{"w": {Models: []string{"mine/*"}, Model: "mine/a"}}}
	}
	if err := ok().CheckModels(); err != nil {
		t.Fatal(err)
	}
	for want, f := range map[string]func(*Config){
		"needs provider_keys.mine": func(c *Config) { c.ProviderKeys = nil },
		"plain http":               func(c *Config) { c.Endpoints[0].BaseURL = "http://10.0.0.5:4000" },
		"listed twice":             func(c *Config) { c.Endpoints = append(c.Endpoints, c.Endpoints[0]) },
		"want PROVIDER/MODEL":      func(c *Config) { c.Workspaces["w"].Models = []string{"other/*"} },
		"needs parts.models":       func(c *Config) { c.Parts.Models = "" },
	} {
		c := ok()
		f(c)
		if err := c.CheckModels(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	c := ok()
	c.Endpoints[0].BaseURL, c.Endpoints[0].AllowHTTP = "http://10.0.0.5:4000", true
	if err := c.CheckModels(); err != nil {
		t.Errorf("allow_http: %v", err)
	}
}
