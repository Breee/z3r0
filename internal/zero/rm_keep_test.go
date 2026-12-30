package zero

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// Finding 4: when the key cannot be revoked at the endpoint, zero rm keeps
// the key on record and fails, as the forge and MCP paths do. The only copy
// of a live key is never dropped.
func TestRmKeepsTheKeyWhenRevokeFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	state := t.TempDir()
	s := &Sandbox{Name: "zero-a", State: state, LiteLLM: srv.URL}
	if err := os.WriteFile(filepath.Join(state, "models.key"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, extKeyFile), []byte("sk-live"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.revokeModelKey(); err == nil {
		t.Fatal("revoke failed but no error")
	}
	if _, err := os.Stat(filepath.Join(state, extKeyFile)); err != nil {
		t.Fatalf("external key dropped after a failed revoke: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, "models.key")); err != nil {
		t.Fatalf("key marker dropped after a failed revoke: %v", err)
	}
}
