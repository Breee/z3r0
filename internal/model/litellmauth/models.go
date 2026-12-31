package litellmauth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
)

// LiteLLMSpecialNames are never a model; a listed id with one is skipped.
var LiteLLMSpecialNames = []string{"all-team-models", "all-proxy-models", "no-default-models"}

// ListModels reads the model ids the signed-in user may use, in the order the
// proxy lists them (/v1/models, with the user's token). It is the default grant
// of a workspace with litellm and no models: key (ADR 0105). An empty answer is
// an error: a key is never minted with an empty list (LiteLLM reads that as
// every model).
func ListModels(ctx context.Context, r *Refresher) ([]string, error) {
	access, _, err := r.Access(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.C.Base+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	var v struct {
		Data []struct {
			ID   string `json:"id"`
			Mode string `json:"mode"`
		} `json:"data"`
	}
	if err := r.C.do(req, &v); err != nil {
		return nil, fmt.Errorf("litellm: list models: %w", err)
	}
	var ids []string
	seen := map[string]bool{}
	for _, d := range v.Data {
		// a model with a mode opencode cannot chat with (embedding, image) is
		// not a grant zero makes; no mode is kept (as litellm.Models does)
		if d.Mode != "" && d.Mode != "chat" && d.Mode != "responses" {
			continue
		}
		if d.ID != "" && !seen[d.ID] && !slices.Contains(LiteLLMSpecialNames, d.ID) {
			seen[d.ID] = true
			ids = append(ids, d.ID)
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("litellm: the proxy lists no model for your sign-in; name the models in the workspace (models:), or give the user models at the proxy")
	}
	return ids, nil
}
