package zero

import "testing"

// The direct Copilot path (ADR 0029) is for setups without litellm only. Its
// gate is litellm, not the models list: a workspace with litellm never gets the
// host's token, and one without litellm gets it as before (no widening).
func TestCopilotPathOnlyWithoutLiteLLM(t *testing.T) {
	for _, tc := range []struct {
		name    string
		litellm string
		models  []string
		all     bool
		want    bool
	}{
		{"no litellm, no models", "", nil, false, true},
		{"no litellm, models set", "", []string{"economy"}, false, true},
		{"litellm, explicit models", "https://llm.example.com", []string{"economy"}, false, false},
		{"litellm, default all", "https://llm.example.com", nil, true, false},
		{"litellm, models none", "https://llm.example.com", nil, false, false},
	} {
		s := &Sandbox{LiteLLM: tc.litellm, Models: tc.models, ModelsAll: tc.all}
		if got := s.copilotAllowed(); got != tc.want {
			t.Errorf("%s: copilotAllowed = %v, want %v", tc.name, got, tc.want)
		}
	}
}
