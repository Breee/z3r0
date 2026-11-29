package openshell

import (
	"reflect"
	"testing"

	"github.com/Breee/z3r0/internal/core"

	"go.yaml.in/yaml/v3"
)

// TestProfileYAML checks that rendering a neutral credential type gives the
// same OpenShell profile as the yaml files zero used to embed.
func TestProfileYAML(t *testing.T) {
	cases := []struct {
		name string
		t    core.CredentialType
		old  string
	}{
		{
			name: "gitlab",
			t: core.CredentialType{
				ID: "zero-gitlab-token", DisplayName: "zero GitLab token",
				Description: "Per-sandbox fine-grained GitLab token", Category: "source_control",
				Name: "token", CredentialDescription: "fine-grained project token minted by zero",
				Env: []string{"GITLAB_TOKEN"}, Auth: "basic", Header: "authorization",
			},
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
			t: core.CredentialType{
				ID: "zero-model-key", DisplayName: "zero model proxy key",
				Description: "Key of one sandbox at zero's model proxy", Category: "inference",
				Name: "key", CredentialDescription: "Model proxy key",
				Env: []string{"LITELLM_API_KEY"}, Auth: "bearer", Header: "authorization",
			},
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
		{
			name: "copilot",
			t: core.CredentialType{
				ID: "zero-copilot", DisplayName: "zero Copilot",
				Description: "GitHub Copilot OAuth token for opencode", Category: "inference",
				Name: "token", CredentialDescription: "GitHub OAuth token with Copilot access",
				Env: []string{"COPILOT_TOKEN"}, Auth: "bearer", Header: "authorization",
				Hosts:    []string{"api.githubcopilot.com"},
				Binaries: []string{"/usr/local/libexec/opencode/node_modules/@opencode/cli/bin/opencode.exe"},
			},
			old: `# Provider profile for GitHub Copilot as model provider (ADR 0029). The sandbox
# only sees a placeholder in COPILOT_TOKEN; the proxy swaps in the host's
# Copilot OAuth token on api.githubcopilot.com requests from opencode.
id: zero-copilot
display_name: zero Copilot
description: GitHub Copilot OAuth token for opencode
category: inference
credentials:
  - name: token
    description: GitHub OAuth token with Copilot access
    env_vars: [COPILOT_TOKEN]
    required: true
    auth_style: bearer
    header_name: authorization
endpoints:
  - host: api.githubcopilot.com
    port: 443
    protocol: rest
    access: read-write
    enforcement: enforce
binaries: [/usr/local/libexec/opencode/node_modules/@opencode/cli/bin/opencode.exe]
`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got, want any
			rendered := ProfileYAML(c.t)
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
