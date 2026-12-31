package workspace

import "testing"

// Item 4 (#552): CheckModelName refuses the forms LiteLLM reads as a pattern
// or a grant, and accepts the LiteLLM model names.
func TestCheckModelNameRefuses(t *testing.T) {
	for _, m := range []string{
		"", "*", "a*", "all-team-models", "all-proxy-models", "no-default-models",
		"/llama", "llama/", "a//b", "a/b/", " economy", "economy ",
	} {
		if err := CheckModelName(m); err == nil {
			t.Errorf("CheckModelName(%q) = nil, want refusal", m)
		}
	}
}

func TestCheckModelNameAccepts(t *testing.T) {
	for _, m := range []string{"economy", "ollama/llama3.2:3b", "a/b/c"} {
		if err := CheckModelName(m); err != nil {
			t.Errorf("CheckModelName(%q) = %v, want nil", m, err)
		}
	}
}
