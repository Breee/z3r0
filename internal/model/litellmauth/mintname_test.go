package litellmauth

import (
	"slices"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

// Item 4 (#552): a model name that LiteLLM would read as a pattern or a grant
// is refused at mint, the same as in models:.
func TestCheckMintNameRefusesWidening(t *testing.T) {
	for _, m := range []string{
		"", "*", "a*", "all-team-models", "all-proxy-models", "no-default-models",
		"/llama", "llama/", "a//b", "a/b/", " economy", "economy ", "a b",
	} {
		if err := checkMintName(m); err == nil {
			t.Errorf("checkMintName(%q) = nil, want refusal", m)
		}
	}
}

func TestCheckMintNameAcceptsModelNames(t *testing.T) {
	for _, m := range []string{"economy", "ollama/llama3.2:3b", "a/b/c"} {
		if err := checkMintName(m); err != nil {
			t.Errorf("checkMintName(%q) = %v, want nil", m, err)
		}
	}
}

// The mint check and the models: check read one rule, so they cannot drift.
func TestCheckMintNameMatchesModelNameRule(t *testing.T) {
	for _, m := range []string{"economy", "*", "a/", "/a", "a//b", "x:y"} {
		want := core.ModelNameRe.MatchString(m)
		got := checkMintName(m) == nil
		if m != "" && got != want && !slices.Contains(core.LiteLLMSpecialModels, m) {
			t.Errorf("checkMintName(%q) accepted=%v, ModelNameRe accepted=%v", m, got, want)
		}
	}
}
