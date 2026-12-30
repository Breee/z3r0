package zero

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"github.com/Breee/z3r0/internal/core"
	"github.com/Breee/z3r0/internal/model/litellmauth"
)

// LiteLLMLogin is the sign-in to one LiteLLM endpoint (ADR 0105), a core.Login.
// The token goes to the OS keyring; --insecure-storage keeps it in a 0600 file.
// A token file, if given, is read here and never passed on.
type LiteLLMLogin struct {
	Endpoint  string
	Insecure  bool
	TokenFile string
}

var _ core.Login = LiteLLMLogin{}

func (l LiteLLMLogin) Name() string { return "litellm" }

// Target is the endpoint as given (the client normalises it on use).
func (l LiteLLMLogin) Target() string { return l.Endpoint }

func (l LiteLLMLogin) storage() litellmauth.Storage {
	if l.Insecure {
		return litellmauth.File
	}
	return litellmauth.Resolve(litellmDir(), l.Endpoint)
}

func (l LiteLLMLogin) client() (*litellmauth.Client, error) {
	if l.Endpoint == "" {
		return nil, fmt.Errorf("the LiteLLM endpoint is needed: --endpoint https://llm.example.com")
	}
	return litellmauth.New(l.Endpoint)
}

func (l LiteLLMLogin) Status() error {
	c, err := l.client()
	if err != nil {
		return err
	}
	if _, err := litellmauth.Load(l.storage(), litellmDir(), c.Base); err != nil {
		return fmt.Errorf("not signed in; sign in: zero auth login litellm --endpoint %s", c.Base)
	}
	return nil
}

func (l LiteLLMLogin) Login(out io.Writer) error {
	c, err := l.client()
	if err != nil {
		return err
	}
	if l.TokenFile != "" {
		tok, err := litellmauth.ProvidedFrom(l.TokenFile)
		if err != nil {
			return err
		}
		if err := litellmauth.CanMintKeys(context.Background(), c, tok); err != nil {
			return err
		}
		return litellmauth.Save(l.storage(), litellmDir(), litellmauth.Session{Endpoint: c.Base, RefreshToken: tok})
	}
	_, err = litellmauth.Login(context.Background(), c, l.storage(), litellmDir(), out)
	return err
}

func (l LiteLLMLogin) Logout() error {
	c, err := l.client()
	if err != nil {
		return err
	}
	return litellmauth.Logout(context.Background(), c, l.storage(), litellmDir())
}

// Plaintext reports a file-stored sign-in for this endpoint.
func (l LiteLLMLogin) Plaintext() bool {
	c, err := l.client()
	return err == nil && litellmauth.PlaintextFor(litellmDir(), c.Base)
}

// litellmDir is the file-storage directory (only used with --insecure-storage).
func litellmDir() string { return filepath.Join(core.StateRoot(), "litellm") }
