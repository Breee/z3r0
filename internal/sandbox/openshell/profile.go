package openshell

import (
	"github.com/Breee/z3r0/internal/core"

	"go.yaml.in/yaml/v3"
)

type profileCredential struct {
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	EnvVars     []string `yaml:"env_vars"`
	Required    bool     `yaml:"required"`
	AuthStyle   string   `yaml:"auth_style"`
	HeaderName  string   `yaml:"header_name"`
}

type profileEndpoint struct {
	Host        string `yaml:"host"`
	Port        int    `yaml:"port"`
	Protocol    string `yaml:"protocol"`
	Access      string `yaml:"access"`
	Enforcement string `yaml:"enforcement"`
}

type profile struct {
	ID          string              `yaml:"id"`
	DisplayName string              `yaml:"display_name"`
	Description string              `yaml:"description"`
	Category    string              `yaml:"category"`
	Credentials []profileCredential `yaml:"credentials"`
	Endpoints   []profileEndpoint   `yaml:"endpoints,omitempty"`
	Binaries    []string            `yaml:"binaries,omitempty"`
}

// ProfileYAML renders a credential type as an OpenShell provider profile.
// The values every zero credential shares are fixed here, not in core.
func ProfileYAML(t core.CredentialType) []byte {
	p := profile{
		ID:          t.ID,
		DisplayName: t.DisplayName,
		Description: t.Description,
		Category:    t.Category,
		Credentials: []profileCredential{{
			Name:        t.Name,
			Description: t.CredentialDescription,
			EnvVars:     t.Env,
			Required:    true,
			AuthStyle:   t.Auth,
			HeaderName:  t.Header,
		}},
		Binaries: t.Binaries,
	}
	for _, h := range t.Hosts {
		p.Endpoints = append(p.Endpoints, profileEndpoint{h, 443, "rest", "read-write", "enforce"})
	}
	b, _ := yaml.Marshal(p)
	return b
}
