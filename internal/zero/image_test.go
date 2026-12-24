package zero

import "testing"

// TestResolveImagePrecedence: workspace image: > Z3R0_IMAGE > built-in default.
func TestResolveImagePrecedence(t *testing.T) {
	const def = "ghcr.io/breee/z3r0-dev@sha256:default"
	cases := []struct {
		name, ws, env, want string
	}{
		{"nothing set uses the default", "", "", def},
		{"env alone replaces the default", "", "localhost/env:1", "localhost/env:1"},
		{"workspace alone replaces the default", "localhost/ws:1", "", "localhost/ws:1"},
		{"workspace beats env", "localhost/ws:1", "localhost/env:1", "localhost/ws:1"},
		{"workspace beats env even when both are set to the same", "x/y:1", "x/y:1", "x/y:1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveImage(tc.ws, tc.env, def); got != tc.want {
				t.Errorf("resolveImage(%q, %q) = %q, want %q", tc.ws, tc.env, got, tc.want)
			}
		})
	}
}
