package litellmauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// MaxDuration caps a minted key. The proxy accepted a 900-day key (PoC 58), so
// zero caps it itself.
const MaxDuration = 7 * 24 * time.Hour

// Mint asks the proxy for one key for one sandbox. zero sets the model list
// and the duration; the proxy does not check either (PoC 58). The key is
// returned to the caller only; it is never logged.
func Mint(ctx context.Context, r *Refresher, alias string, models []string, ttl time.Duration) (string, error) {
	// An empty list is read by LiteLLM as every model of the user (ADR 0105):
	// refused here, whatever the caller passed.
	if len(models) == 0 {
		return "", errors.New("litellm: a key needs at least one model; an empty list would grant every model")
	}
	for _, m := range models {
		if err := checkMintName(m); err != nil {
			return "", err
		}
	}
	if ttl <= 0 || ttl > MaxDuration {
		ttl = MaxDuration
	}
	access, _, err := r.Access(ctx)
	if err != nil {
		return "", err
	}
	body := mintBody(models, ttl, alias)
	var out struct {
		Key string `json:"key"`
	}
	if err := r.C.authJSON(ctx, access, "/key/generate", body, &out); err != nil {
		return "", fmt.Errorf("litellm: mint key: %w", err)
	}
	if !strings.HasPrefix(out.Key, "sk-") {
		return "", errors.New("litellm: mint answer has no key")
	}
	return out.Key, nil
}

// Unmint deletes a key the caller minted. A key that is already gone is not
// an error.
func Unmint(ctx context.Context, r *Refresher, key string) error {
	access, _, err := r.Access(ctx)
	if err != nil {
		return err
	}
	err = r.C.authJSON(ctx, access, "/key/delete", map[string]any{"keys": []string{key}}, nil)
	if err != nil && strings.Contains(err.Error(), "404") {
		return nil
	}
	if err != nil {
		return fmt.Errorf("litellm: delete key: %w", err)
	}
	return nil
}

// authJSON posts JSON with the access token. Redirects are not followed; the
// error names the status and never the body.
func (c *Client) authJSON(ctx context.Context, access, path string, body any, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	// bytes.Reader, not io.NopCloser: Go sends a length only for a known
	// reader type. A wrapped body goes out chunked, and proxies that read
	// Content-Length (the stand-in did) see an empty body.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

// mintBody is the request to /key/generate. key_type llm_api keeps the key on
// the model routes: without it a non-admin key could create keys and list the
// hashes of all keys (LiteLLM 1.115.0, reproduced on the stand-in; ADR 0105).
// allowed_routes is not sent: a non-admin is refused it (403).
func mintBody(models []string, ttl time.Duration, alias string) map[string]any {
	return map[string]any{
		"models":    models,
		"duration":  fmt.Sprintf("%ds", int(ttl.Seconds())),
		"key_alias": alias,
		"key_type":  "llm_api",
	}
}

// checkMintName refuses what would widen the key: a LiteLLM special value, a
// wildcard, or an empty or odd name. The names are otherwise passed unchanged.
func checkMintName(m string) error {
	if m == "" || !core.ModelNameRe.MatchString(m) {
		return fmt.Errorf("litellm: model %q is not a model name", m)
	}
	if slices.Contains(core.LiteLLMSpecialModels, m) {
		return fmt.Errorf("litellm: model %q is a LiteLLM grant to all or no models; name the models one by one", m)
	}
	return nil
}
