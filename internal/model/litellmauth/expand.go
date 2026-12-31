package litellmauth

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// ExpandModels turns the configured model patterns into the concrete model
// ids the signed-in user may use. LiteLLM's /key/generate needs concrete ids:
// a "provider/*" entry minted as is gives a key with no model at all. A
// pattern is either a full id, which must be listed, or "prefix/*", which
// matches only the listed ids that start with "prefix/" (never broader). A
// pattern that matches nothing is an error: an empty list is never minted,
// because LiteLLM reads an empty models list as all the user's models.
func ExpandModels(ctx context.Context, r *Refresher, patterns []string) ([]string, error) {
	if len(patterns) == 0 {
		return nil, fmt.Errorf("litellm: no model patterns to expand")
	}
	access, _, err := r.Access(ctx)
	if err != nil {
		return nil, err
	}
	listed, err := listModels(ctx, r.C, access)
	if err != nil {
		return nil, err
	}
	return matchModels(patterns, listed, r.C.Base)
}

// matchModels is the pure part of ExpandModels: the ids of listed that the
// patterns cover, sorted and unique. base names the endpoint in the error.
func matchModels(patterns, listed []string, base string) ([]string, error) {
	var out []string
	for _, p := range patterns {
		var hit []string
		switch {
		case strings.HasSuffix(p, "/*") && len(p) > 2:
			prefix := strings.TrimSuffix(p, "*")
			for _, id := range listed {
				if strings.HasPrefix(id, prefix) && len(id) > len(prefix) {
					hit = append(hit, id)
				}
			}
		case p != "" && !strings.Contains(p, "*"):
			if slices.Contains(listed, p) {
				hit = []string{p}
			}
		default:
			return nil, fmt.Errorf("litellm: model pattern %q is not a model id or provider/*", p)
		}
		if len(hit) == 0 {
			return nil, fmt.Errorf("litellm: model pattern %q matches no model your sign-in on %s can use; check: zero auth status litellm (and the models in the workspace config)", p, base)
		}
		out = append(out, hit...)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// listModels reads the ids of /v1/models with the signed-in user's token.
func listModels(ctx context.Context, c *Client, access string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+access)
	var v struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.do(req, &v); err != nil {
		return nil, fmt.Errorf("litellm: list models: %w", err)
	}
	var ids []string
	for _, d := range v.Data {
		if d.ID != "" {
			ids = append(ids, d.ID)
		}
	}
	return ids, nil
}
