package litellmauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Finding 3b (#537): after invalid_grant, zero re-reads the stored session and
// deletes nothing when it has changed. Here another process rotates the token
// while this refresh is in flight: the new token must survive.
func TestInvalidGrantKeepsTheTokenAnotherProcessRotated(t *testing.T) {
	dir := t.TempDir()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/litellm-cli-auth", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(Discovery{ContractVersion: 1, Issuer: srv.URL,
			AuthorizationEndpoint: srv.URL + "/authorize", TokenEndpoint: srv.URL + "/token",
			RegistrationEndpoint: srv.URL + "/register", RevocationEndpoint: srv.URL + "/revoke",
			Resource: srv.URL, CodeChallengeMethods: []string{"S256"}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		// The other process rotates r0 -> r1 now, after this process loaded r0.
		if err := Save(File, dir, Session{Endpoint: srv.URL, ClientID: "cid", RefreshToken: "r1"}); err != nil {
			t.Errorf("save: %v", err)
		}
		w.WriteHeader(400)
		w.Write([]byte(`{"error":"invalid_grant"}`))
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()
	c, _ := New(srv.URL)
	if err := Save(File, dir, Session{Endpoint: c.Base, ClientID: "cid", RefreshToken: "r0"}); err != nil {
		t.Fatal(err)
	}
	r := &Refresher{C: c, Storage: File, Dir: dir}
	if _, _, err := r.Access(context.Background()); err == nil {
		t.Fatal("a refused refresh returned a token")
	}
	s, err := Load(File, dir, c.Base)
	if err != nil {
		t.Fatalf("the rotated session was deleted: %v", err)
	}
	if s.RefreshToken != "r1" {
		t.Fatalf("stored token = %q, want the other process's r1", s.RefreshToken)
	}
}
