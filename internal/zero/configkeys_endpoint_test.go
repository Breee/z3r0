package zero

import "testing"

// A key for an endpoint's name is accepted (docs/content/docs/providers.md);
// an unknown name with a bad shape is not.
func TestProviderKeyForEndpointName(t *testing.T) {
	for _, name := range []string{"provider_keys.mine", "provider_keys.openai", "provider_keys.anthropic"} {
		if _, ok := find(name); !ok {
			t.Errorf("find(%q) refused; the documented endpoint key must be accepted", name)
		}
	}
	for _, name := range []string{"provider_keys.", "provider_keys.Bad_Name", "provider_keys.waytoolongendpointname1"} {
		if _, ok := find(name); ok {
			t.Errorf("find(%q) accepted; want refused", name)
		}
	}
}
