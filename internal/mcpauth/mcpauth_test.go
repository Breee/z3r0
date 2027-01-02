package mcpauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// fakeKeyring replaces the OS keyring for one test.
func fakeKeyring(t *testing.T) map[string]string {
	t.Helper()
	store := map[string]string{}
	kSet = func(_, acc, _, v string) error { store[acc] = v; return nil }
	kGet = func(_, acc string) (string, error) {
		v, ok := store[acc]
		if !ok {
			return "", errors.New("not found")
		}
		return v, nil
	}
	kClear = func(_, acc string) error { delete(store, acc); return nil }
	lock = func(string, string) (func(), error) { return func() {}, nil }
	return store
}

// fakeHost serves discovery, registration and the token endpoint. Its
// issuer is its own base URL; opts tweak it for the negative tests.
type opts struct {
	issuer   string // override issuer
	tokenEP  string // override token endpoint
	redirect bool   // token endpoint answers 302
	refresh  string // refresh token the server accepts
}

func fakeHost(t *testing.T, o opts) (*httptest.Server, *[]string) {
	t.Helper()
	seen := &[]string{}
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-authorization-server", func(w http.ResponseWriter, _ *http.Request) {
		iss := srv.URL
		if o.issuer != "" {
			iss = o.issuer
		}
		tep := srv.URL + "/oauth/token"
		if o.tokenEP != "" {
			tep = o.tokenEP
		}
		json.NewEncoder(w).Encode(Discovery{Issuer: iss, AuthorizationEndpoint: srv.URL + "/oauth/authorize",
			TokenEndpoint: tep, RegistrationEndpoint: srv.URL + "/oauth/register",
			RevocationEndpoint: srv.URL + "/oauth/revoke", CodeChallengeMethods: []string{"S256"}})
	})
	mux.HandleFunc("/.well-known/oauth-protected-resource/api/v4/mcp", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"resource": srv.URL + "/api/v4/mcp", "authorization_servers": []string{srv.URL}})
	})
	mux.HandleFunc("/oauth/register", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"client_id": "cid-1"})
	})
	mux.HandleFunc("/oauth/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		*seen = append(*seen, r.Form.Get("resource"))
		if o.redirect {
			http.Redirect(w, r, "https://evil.example.test/steal", http.StatusFound)
			return
		}
		if r.Form.Get("grant_type") == "refresh_token" && r.Form.Get("refresh_token") != o.refresh {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"access_token": "ACCESS-SECRET", "refresh_token": "R1"})
	})
	mux.HandleFunc("/oauth/revoke", func(w http.ResponseWriter, _ *http.Request) {})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, seen
}

func TestDiscoverRefusesIssuerDrift(t *testing.T) {
	srv, _ := fakeHost(t, opts{issuer: "https://other.example.test"})
	c, _ := NewAt(srv.URL, nil)
	if _, err := c.Discover(context.Background()); err == nil || !strings.Contains(err.Error(), "issuer") {
		t.Fatalf("issuer drift accepted: %v", err)
	}
}

func TestDiscoverRefusesForeignEndpoint(t *testing.T) {
	srv, _ := fakeHost(t, opts{tokenEP: "https://evil.example.test/oauth/token"})
	c, _ := NewAt(srv.URL, nil)
	if _, err := c.Discover(context.Background()); err == nil {
		t.Fatal("token endpoint on another origin accepted")
	}
}

func TestNewRefusesPlainHTTPRemote(t *testing.T) {
	if _, err := NewAt("http://gitlab.example.test", nil); err == nil {
		t.Fatal("plain http to a remote host accepted")
	}
}

func TestLoginStateMismatchRefused(t *testing.T) {
	srv, _ := fakeHost(t, opts{})
	fakeKeyring(t)
	c, _ := NewAt(srv.URL, nil)
	in := strings.NewReader("http://127.0.0.1:1/callback?code=X&state=WRONG\n")
	var out strings.Builder
	_, err := c.Login(context.Background(), "", in, &out)
	if err == nil || !strings.Contains(err.Error(), "state") {
		t.Fatalf("state mismatch accepted: %v", err)
	}
}

func TestTokenRedirectRefused(t *testing.T) {
	srv, _ := fakeHost(t, opts{redirect: true})
	c, _ := NewAt(srv.URL, nil)
	_, err := c.tokenCall(context.Background(), srv.URL+"/oauth/token", url.Values{"grant_type": {"refresh_token"}})
	if err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("token redirect followed: %v", err)
	}
}

func TestLoginStoresOnlyRefreshAndRefreshStaysOnEndpoint(t *testing.T) {
	srv, seen := fakeHost(t, opts{refresh: "R0"})
	store := fakeKeyring(t)
	c, _ := NewAt(srv.URL, nil)
	s := Session{Host: c.hostName(), Issuer: srv.URL, TokenEndpoint: srv.URL + "/oauth/token", RevocationEndpoint: srv.URL + "/oauth/revoke", ClientID: "cid-1", RefreshToken: "R0"}
	if err := save(s); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(store[c.hostName()], "ACCESS-SECRET") {
		t.Fatal("access token written to the keyring")
	}
	tok, err := c.Access(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Access: %v", err)
	}
	if tok != "ACCESS-SECRET" {
		t.Fatalf("access %q", tok)
	}
	for _, r := range *seen {
		if r != srv.URL+"/api/v4/mcp" {
			t.Fatalf("resource %q not the MCP endpoint", r)
		}
	}
	loaded, _ := Load(c.hostName())
	if loaded.RefreshToken != "R1" {
		t.Fatalf("rotated refresh token not stored: %q", loaded.RefreshToken)
	}
}

func TestAccessRefusesChangedTokenEndpoint(t *testing.T) {
	srv, _ := fakeHost(t, opts{refresh: "R0"})
	fakeKeyring(t)
	c, _ := NewAt(srv.URL, nil)
	_ = save(Session{Host: c.hostName(), Issuer: srv.URL, TokenEndpoint: "https://old.example.test/oauth/token", ClientID: "cid-1", RefreshToken: "R0"})
	if _, err := c.Access(context.Background(), t.TempDir()); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("endpoint drift accepted: %v", err)
	}
}

func TestErrorsNeverCarryTheBody(t *testing.T) {
	srv, _ := fakeHost(t, opts{refresh: "other"})
	fakeKeyring(t)
	c, _ := NewAt(srv.URL, nil)
	_ = save(Session{Host: c.hostName(), Issuer: srv.URL, TokenEndpoint: srv.URL + "/oauth/token", ClientID: "cid-1", RefreshToken: "SECRET-REFRESH"})
	_, err := c.Access(context.Background(), t.TempDir())
	if err == nil || strings.Contains(err.Error(), "SECRET-REFRESH") {
		t.Fatalf("error leaks the refresh token: %v", err)
	}
}

func TestLogoutClearsKeyring(t *testing.T) {
	srv, _ := fakeHost(t, opts{})
	store := fakeKeyring(t)
	c, _ := NewAt(srv.URL, nil)
	_ = save(Session{Host: c.hostName(), Issuer: srv.URL, TokenEndpoint: srv.URL + "/oauth/token", RevocationEndpoint: srv.URL + "/oauth/revoke", ClientID: "cid-1", RefreshToken: "R0"})
	if err := c.Logout(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := store[c.hostName()]; ok {
		t.Fatal("keyring item kept after logout")
	}
}
