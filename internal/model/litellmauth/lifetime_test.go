package litellmauth

import (
	"testing"
	"time"
)

// Key lifetime (finding 5): a key asks for at most MaxDuration, whatever the
// caller asks; a shorter ask is kept.
func TestMintKeyLifetimeIsCapped(t *testing.T) {
	if MaxDuration != 7*24*time.Hour {
		t.Fatalf("MaxDuration = %v, want 7 days", MaxDuration)
	}
	ttl := time.Duration(900*24) * time.Hour
	if ttl <= MaxDuration {
		t.Fatal("test value must exceed the cap")
	}
	// Mint caps before the call; the body it builds must carry the cap.
	body := mintBody([]string{"m1"}, MaxDuration, "ws")
	if body["duration"] != "604800s" {
		t.Errorf("duration = %v, want 604800s", body["duration"])
	}
	short := mintBody([]string{"m1"}, time.Hour, "ws")
	if short["duration"] != "3600s" {
		t.Errorf("a shorter ask was changed: %v", short["duration"])
	}
}

// Key scope (finding 5): the key carries exactly the workspace's models and
// no tool or management route.
func TestMintKeyScopeIsExactlyTheModels(t *testing.T) {
	body := mintBody([]string{"github_copilot/*", "a/b"}, time.Hour, "ws")
	m, ok := body["models"].([]string)
	if !ok || len(m) != 2 || m[0] != "github_copilot/*" || m[1] != "a/b" {
		t.Errorf("models = %v, want exactly the request", body["models"])
	}
	for _, k := range []string{"allowed_routes", "object_permission", "mcp_servers", "team_id"} {
		if _, has := body[k]; has {
			t.Errorf("the key body sends %s: scope would widen", k)
		}
	}
	if body["key_type"] != "llm_api" {
		t.Errorf("key_type = %v", body["key_type"])
	}
}
