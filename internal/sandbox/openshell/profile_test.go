package openshell_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/forge/gitlab"
	"github.com/Breee/z3r0/internal/model/litellm"
	"github.com/Breee/z3r0/internal/sandbox/openshell"

	"go.yaml.in/yaml/v3"
)

// TestProfileYAML checks that the real credential types render the same
// OpenShell profiles as the yaml files zero used to embed.
func TestProfileYAML(t *testing.T) {
	cases := []struct {
		name string
		t    core.CredentialType
		old  string
	}{
		{
			name: "gitlab",
			t:    (gitlab.Forge{HostName: "gitlab.com"}).CredentialType(),
			old: `# Provider profile for the per-sandbox GitLab token (D20). The sandbox only
# sees a placeholder in GITLAB_TOKEN. The profile has no endpoint: where the
# token may go is in the sandbox's policy (rule "forge"), limited to the
# workspace's projects (#52, ADR 0046).
id: zero-gitlab-token
display_name: zero GitLab token
description: Per-sandbox fine-grained GitLab token
category: source_control
credentials:
  - name: token
    description: fine-grained project token minted by zero
    env_vars: [GITLAB_TOKEN]
    required: true
    auth_style: basic
    header_name: authorization
`,
		},
		{
			name: "model key",
			t:    litellm.KeyType(),
			old: `# The model proxy key of a sandbox (ADR 0049, PoC 20). No endpoint here: the
# sandbox's models rule binds it to the proxy, nothing else gets it.
id: zero-model-key
display_name: zero model proxy key
description: Key of one sandbox at zero's model proxy
category: inference
credentials:
  - name: key
    description: Model proxy key
    env_vars: [LITELLM_API_KEY]
    required: true
    auth_style: bearer
    header_name: authorization
`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rendered, err := openshell.ProfileYAML(c.t)
			if err != nil {
				t.Fatal(err)
			}
			var got, want any
			if err := yaml.Unmarshal(rendered, &got); err != nil {
				t.Fatal(err)
			}
			if err := yaml.Unmarshal([]byte(c.old), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("rendered profile differs from the old yaml:\n%s\nwant:\n%s", rendered, c.old)
			}
		})
	}
}

func TestProfileYAMLGrant(t *testing.T) {
	out, err := openshell.ProfileYAML(litellm.GrantType("http://127.0.0.1:18095/token", "zero-cp", []string{"/usr/bin/curl"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"token_grant:", "grant_type: client_credentials", "token_endpoint: http://127.0.0.1:18095/token",
		"jwt_svid_audience: zero-cp", "jwt-spiffe", "port: 18096", "path: /v1/models", "/usr/bin/curl"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("profile lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(string(out), "env_vars") {
		t.Errorf("a granted credential has no env var:\n%s", out)
	}
}

func TestProfileYAMLGrantEndpoints(t *testing.T) {
	out, err := openshell.ProfileYAML(core.CredentialType{
		ID: "zero-gitlab-grant-test", DisplayName: "t", Description: "t", Category: "source_control",
		Name: "access_token", CredentialDescription: "t", Auth: "bearer", Header: "Authorization",
		Binaries: []string{"/usr/bin/git", "/usr/lib/git-core/git-remote-http"},
		Grant: &core.TokenGrant{
			TokenEndpoint: "http://127.0.0.1:18095/token/forge", Audience: "zero-cp",
			Endpoints: []core.GrantEndpoint{
				{Host: "host.openshell.internal", Port: 18095, Rules: []core.EgressRule{{Method: "GET", Path: "/**"}, {Method: "POST", Path: "/**"}}},
				{Host: "gitlab.com", Port: 443, EncodedSlash: true, Rules: []core.EgressRule{{Method: "GET", Path: "/api/v4/projects/1"}}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"token_endpoint: http://127.0.0.1:18095/token/forge", "host.openshell.internal", "port: 18095",
		"gitlab.com", "allow_encoded_slash: true", "/api/v4/projects/1", "git-remote-http"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("profile lacks %q:\n%s", want, out)
		}
	}
}
