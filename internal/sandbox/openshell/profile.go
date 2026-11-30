package openshell

import (
	"github.com/Breee/z3r0/internal/core"

	"go.yaml.in/yaml/v3"
)

type profileCredential struct {
	Name        string        `yaml:"name"`
	Description string        `yaml:"description"`
	EnvVars     []string      `yaml:"env_vars,omitempty"`
	Required    bool          `yaml:"required"`
	AuthStyle   string        `yaml:"auth_style"`
	HeaderName  string        `yaml:"header_name"`
	TokenGrant  *profileGrant `yaml:"token_grant,omitempty"`
}

type profileGrant struct {
	GrantType           string `yaml:"grant_type"`
	TokenEndpoint       string `yaml:"token_endpoint"`
	Audience            string `yaml:"jwt_svid_audience"`
	ClientAssertionType string `yaml:"client_assertion_type"`
	CacheTTL            string `yaml:"cache_ttl"`
}

type profileRule struct {
	Allow map[string]any `yaml:"allow"`
}

type profileEndpoint struct {
	Host        string        `yaml:"host"`
	Port        int           `yaml:"port"`
	Protocol    string        `yaml:"protocol"`
	Access      string        `yaml:"access,omitempty"`
	Enforcement string        `yaml:"enforcement"`
	EncSlash    bool          `yaml:"allow_encoded_slash,omitempty"`
	Rules       []profileRule `yaml:"rules,omitempty"`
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
func ProfileYAML(t core.CredentialType) ([]byte, error) {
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
		p.Endpoints = append(p.Endpoints, profileEndpoint{Host: h, Port: 443, Protocol: "rest", Access: "read-write", Enforcement: "enforce"})
	}
	if g := t.Grant; g != nil {
		// cache_ttl 0s: the token endpoint is asked on every request, so a
		// withdrawn grant ends at once (PoC 42).
		p.Credentials[0].TokenGrant = &profileGrant{"client_credentials", g.TokenEndpoint, g.Audience,
			"urn:ietf:params:oauth:client-assertion-type:jwt-spiffe", "0s"}
		p.Endpoints = nil
		for _, ge := range g.Endpoints {
			e := profileEndpoint{Host: ge.Host, Port: ge.Port, Protocol: "rest", Enforcement: "enforce", EncSlash: ge.EncodedSlash}
			for _, r := range ge.Rules {
				e.Rules = append(e.Rules, profileRule{r.Matcher()})
			}
			p.Endpoints = append(p.Endpoints, e)
		}
	}
	return yaml.Marshal(p)
}
