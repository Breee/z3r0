// Package litellmext is the model path through an external LiteLLM (ADR 0105):
// one narrow key per workspace, minted on the host with the user's sign-in
// and deleted when the workspace goes. It is a core.ModelProvider. The key
// never enters the sandbox by a file of zero's; the caller binds it the same
// way any sandbox credential is bound.
package litellmext

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellmauth"
)

// Proxy is the external LiteLLM as a core.ModelProvider.
type Proxy struct {
	Endpoint string // the external LiteLLM's URL (config litellm)
	Dir      string // file-storage directory (--insecure-storage only)
	Storage  litellmauth.Storage
	Alias    string // key alias: the workspace's name at the proxy
	Key      string // the key minted for the workspace, if known: deletion needs it
}

var _ core.ModelProvider = Proxy{}

func (Proxy) Name() string { return "litellm" }

// Check reports the sign-in, as the doctor does for the other services.
func (p Proxy) Check() []core.Check {
	return []core.Check{{Name: "AI model service: sign-in", Problem: p.signInProblem()}}
}

func (p Proxy) client() (*litellmauth.Client, error) {
	if p.Endpoint == "" {
		return nil, errors.New("litellm endpoint not set: zero config set --global litellm https://llm.example.com")
	}
	return litellmauth.New(p.Endpoint)
}

func (p Proxy) signInProblem() string {
	c, err := p.client()
	if err != nil {
		return err.Error()
	}
	st := p.storage()
	if _, err := litellmauth.Load(st, p.Dir, c.Base); err != nil {
		return fmt.Sprintf("not signed in to %s; sign in: zero auth login litellm --endpoint %s", c.Base, c.Base)
	}
	return ""
}

// Ensure checks that the sign-in works: nothing else is started on the host.
func (p Proxy) Ensure(out io.Writer) error {
	if msg := p.signInProblem(); msg != "" {
		return errors.New(msg)
	}
	return nil
}

// Grant mints a new key for the workspace with its models, on every call. The
// key is the credential's secret. The external LiteLLM's keep rule is not carried
// over: a key is not reused, so its models and lifetime are always the ones zero
// asks for now.
func (p Proxy) Grant(ws string, models []string) (core.ModelAccess, error) {
	a := core.ModelAccess{
		Credential: core.Credential{Env: "LLM_API_KEY"},
		BaseURL:    p.Endpoint,
		API:        "openai",
	}
	if len(models) == 0 {
		return a, errors.New("litellm: a workspace key needs at least one model")
	}
	c, err := p.client()
	if err != nil {
		return a, err
	}
	r := &litellmauth.Refresher{C: c, Storage: p.storage(), Dir: p.Dir}
	// The configured patterns (provider/*) become the concrete ids the sign-in
	// can use. Nothing is minted for a pattern that matches none (fail closed).
	ids, err := litellmauth.ExpandModels(context.Background(), r, models)
	if err != nil {
		return a, err
	}
	key, err := litellmauth.Mint(context.Background(), r, p.Alias, ids, litellmauth.MaxDuration)
	if err != nil {
		return a, err
	}
	a.Credential.Secret = key
	for _, m := range ids {
		a.Models = append(a.Models, core.Model{ID: m, Name: m})
	}
	return a, nil
}

// Revoke deletes the workspace's key at the proxy. A key that is not known
// here cannot be deleted by its key; the caller keeps the key until it is.
func (p Proxy) Revoke(ws string) error {
	if p.Key == "" {
		return nil
	}
	c, err := p.client()
	if err != nil {
		return err
	}
	r := &litellmauth.Refresher{C: c, Storage: p.storage(), Dir: p.Dir}
	return litellmauth.Unmint(context.Background(), r, p.Key)
}

func (p Proxy) storage() litellmauth.Storage {
	if p.Storage == "" {
		return litellmauth.Resolve(p.Dir, p.Endpoint)
	}
	return p.Storage
}

// DefaultDir is the file-storage directory under zero's state.
func DefaultDir(stateRoot string) string { return filepath.Join(stateRoot, "litellm") }

// MintTTL is the lifetime zero asks for; the proxy's cap applies on top.
const MintTTL = 7 * 24 * time.Hour
