package litellmauth

import (
	"context"
	"testing"
	"time"
)

func TestMintRefusesNoModelsBeforeAnyCall(t *testing.T) {
	if _, err := Mint(context.Background(), nil, "ws", nil, time.Hour); err == nil {
		t.Fatal("a key without models must be refused")
	}
}

// A minted key is an llm_api key: it cannot reach /key/* or /user/* (ADR 0105).
func TestMintBodyIsLLMAPIKey(t *testing.T) {
	body := mintBody([]string{"m1"}, time.Hour, "ws")
	if body["key_type"] != "llm_api" {
		t.Fatalf("key_type = %v, want llm_api", body["key_type"])
	}
	if body["duration"] != "3600s" {
		t.Fatalf("duration = %v", body["duration"])
	}
	if m := body["models"].([]string); len(m) != 1 || m[0] != "m1" {
		t.Fatalf("models = %v", m)
	}
}
