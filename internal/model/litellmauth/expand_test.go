package litellmauth

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

var listed = []string{"github_copilot/claude-haiku-4.5", "github_copilot/gpt-4.1", "openai/gpt-4o", "github_copilot/"}

func TestMatchWildcardOnlyItsPrefix(t *testing.T) {
	got, err := matchModels([]string{"github_copilot/*"}, listed, "https://llm.example.com")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"github_copilot/claude-haiku-4.5", "github_copilot/gpt-4.1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v (openai/gpt-4o and the bare prefix must not match)", got, want)
	}
}

func TestMatchFullIDMustBeListed(t *testing.T) {
	got, err := matchModels([]string{"openai/gpt-4o"}, listed, "https://llm.example.com")
	if err != nil || !reflect.DeepEqual(got, []string{"openai/gpt-4o"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := matchModels([]string{"openai/gpt-9"}, listed, "https://llm.example.com"); err == nil {
		t.Fatal("an unlisted full id must fail, not be minted")
	}
}

// A pattern that matches nothing fails closed, names the pattern, and names
// the command to check. An empty list is never returned (LiteLLM reads it as
// all the user's models).
func TestMatchEmptyFailsClosedNamingPattern(t *testing.T) {
	got, err := matchModels([]string{"anthropic/*"}, listed, "https://llm.example.com")
	if err == nil || got != nil {
		t.Fatalf("got %v, %v; want an error and no list", got, err)
	}
	for _, want := range []string{"anthropic/*", "zero auth status litellm"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %q", err, want)
		}
	}
}

func TestMatchRefusesBroadOrMalformedPatterns(t *testing.T) {
	for _, p := range []string{"*", "/*", "", "github_copilot/cl*", "*/x"} {
		if got, err := matchModels([]string{p}, listed, "https://llm.example.com"); err == nil {
			t.Fatalf("pattern %q accepted, got %v; it must never be broader than provider/*", p, got)
		}
	}
}

func TestExpandNoPatternsIsAnError(t *testing.T) {
	if _, err := ExpandModels(context.Background(), nil, nil); err == nil {
		t.Fatal("no patterns must be refused before any call (an empty list means all models)")
	}
}

func TestMintNeverSendsEmptyModels(t *testing.T) {
	if _, err := Mint(context.Background(), nil, "ws", []string{}, 1); err == nil {
		t.Fatal("an empty model list must not be minted")
	}
}
