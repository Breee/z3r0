// Package fake is an in-memory core.ForgeHost for tests.
package fake

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/Breee/z3r0/internal/core"
)

// Forge keeps the minted tokens of one signed-in user in memory.
type Forge struct {
	next   int
	tokens []core.Token
	secret map[string]string
}

func New() *Forge { return &Forge{secret: map[string]string{}} }

func (f *Forge) Name() string                        { return "fake" }
func (f *Forge) Host() string                        { return "fake.test" }
func (f *Forge) LoggedIn() error                     { return nil }
func (f *Forge) Env() []string                       { return nil }
func (f *Forge) GitUser() string                     { return "fake" }
func (f *Forge) TokenEnv() string                    { return "FAKE_TOKEN" }
func (f *Forge) ToolURL() string                     { return "https://fake.test/mcp" }
func (f *Forge) CredentialType() core.CredentialType { return core.CredentialType{ID: "fake-token"} }

// Permissions accepts the capabilities and tools the fake knows: none beyond
// the empty list, so any name is an error.
func (f *Forge) Permissions(caps, tools []string) ([]string, error) {
	if len(caps)+len(tools) == 0 {
		return nil, nil
	}
	if len(caps) > 0 && caps[0] != "git.read" {
		return nil, fmt.Errorf("unknown capability %q", caps[0])
	}
	return []string{"read_project"}, nil
}

func (f *Forge) Mint(label string, paths []string, perms []string) (core.MintedToken, error) {
	f.next++
	id := strconv.Itoa(f.next)
	secret := "fake-" + id
	f.tokens = append(f.tokens, core.Token{ID: id, Name: label})
	f.secret[id] = secret
	return core.MintedToken{Secret: secret, ID: id, Name: label}, nil
}

func (f *Forge) Tokens() ([]core.Token, error) {
	return slices.Clone(f.tokens), nil
}

// Revoke removes id only when its name matches; a gone token is not an error.
func (f *Forge) Revoke(id, name string) error {
	for i, t := range f.tokens {
		if t.ID != id {
			continue
		}
		if t.Name != name {
			return fmt.Errorf("revoke token %s: its name is not %s", id, name)
		}
		f.tokens = slices.Delete(f.tokens, i, i+1)
		return nil
	}
	return nil
}

func (f *Forge) DefinitionChanged(token, path, sha string) (string, error) { return "", nil }
func (f *Forge) Guardrails(path string) ([]string, error)                  { return nil, nil }
func (f *Forge) AdminRights() (bool, error)                                { return false, nil }
func (f *Forge) AdminWarning() string                                      { return "" }
func (f *Forge) Egress(paths []string) ([]core.EgressRule, []core.EgressRule, error) {
	return nil, nil, nil
}
