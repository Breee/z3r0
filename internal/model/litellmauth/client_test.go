package litellmauth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeProxy serves a discovery document on its own origin and records the
// last token request. base is set after the server starts.
func fakeProxy(t *testing.T, mutate func(*Discovery), token http.HandlerFunc) (*httptest.Server, *Client) {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/litellm-cli-auth", func(w http.ResponseWriter, _ *http.Request) {
		d := Discovery{ContractVersion: 1, Issuer: srv.URL,
			AuthorizationEndpoint: srv.URL + "/authorize", TokenEndpoint: srv.URL + "/token",
			RegistrationEndpoint: srv.URL + "/register", RevocationEndpoint: srv.URL + "/revoke",
			Resource: srv.URL, CodeChallengeMethods: []string{"S256"}}
		if mutate != nil {
			mutate(&d)
		}
		json.NewEncoder(w).Encode(d)
	})
	if token != nil {
		mux.HandleFunc("/token", token)
	}
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	c, err := New(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return srv, c
}

func TestDiscoverAcceptsContractOnOneOrigin(t *testing.T) {
	_, c := fakeProxy(t, nil, nil)
	if _, err := c.Discover(context.Background()); err != nil {
		t.Fatalf("valid discovery refused: %v", err)
	}
}

func TestDiscoverRefusesWhatTheContractForbids(t *testing.T) {
	for name, mutate := range map[string]func(*Discovery){
		"contract 2":         func(d *Discovery) { d.ContractVersion = 2 },
		"issuer elsewhere":   func(d *Discovery) { d.Issuer = "https://evil.example.org" },
		"token elsewhere":    func(d *Discovery) { d.TokenEndpoint = "https://evil.example.org/token" },
		"resource elsewhere": func(d *Discovery) { d.Resource = "https://evil.example.org" },
		"no S256":            func(d *Discovery) { d.CodeChallengeMethods = []string{"plain"} },
		"no revocation":      func(d *Discovery) { d.RevocationEndpoint = "" },
	} {
		t.Run(name, func(t *testing.T) {
			_, c := fakeProxy(t, mutate, nil)
			if _, err := c.Discover(context.Background()); err == nil {
				t.Fatal("discovery accepted, want refusal")
			}
		})
	}
}

func TestNewRefusesPlainHTTPOffLoopback(t *testing.T) {
	for _, base := range []string{"http://llm.example.com", "ftp://llm.example.com", "not a url"} {
		if _, err := New(base); err == nil {
			t.Errorf("%s accepted", base)
		}
	}
	for _, base := range []string{"https://llm.example.com", "http://127.0.0.1:4000", "http://localhost:4000"} {
		if _, err := New(base); err != nil {
			t.Errorf("%s refused: %v", base, err)
		}
	}
}

func TestPKCEPairMatchesRFC7636(t *testing.T) {
	// RFC 7636 appendix B: this verifier gives this challenge.
	const v = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	if got, want := Challenge(v), "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"; got != want {
		t.Fatalf("challenge %s, want %s", got, want)
	}
	a, _ := Verifier()
	b, _ := Verifier()
	if a == b || len(a) < 43 {
		t.Fatalf("verifiers not random: %q %q", a, b)
	}
}

func TestAuthorizeURLCarriesResourceAndS256(t *testing.T) {
	d := Discovery{AuthorizationEndpoint: "https://llm.example.com/authorize", Resource: "https://llm.example.com"}
	u := AuthorizeURL(d, "cid", "http://127.0.0.1:9/callback", "st", "ch")
	for _, want := range []string{"code_challenge_method=S256", "resource=https%3A%2F%2Fllm.example.com", "state=st"} {
		if !strings.Contains(u, want) {
			t.Errorf("%s missing from %s", want, u)
		}
	}
}

func TestTokenCallNeverFollowsARedirect(t *testing.T) {
	_, c := fakeProxy(t, nil, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example.org/steal", http.StatusFound)
	})
	d, err := c.Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Refresh(context.Background(), d, "cid", "old-refresh")
	if err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("redirect on the token call not refused: %v", err)
	}
	if strings.Contains(err.Error(), "old-refresh") {
		t.Fatalf("error carries the refresh token: %v", err)
	}
}

func TestReusedRefreshIsAnErrorNamingOnlyTheCode(t *testing.T) {
	_, c := fakeProxy(t, nil, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"invalid_grant","error_description":"the refresh token was already used for SECRET-TOKEN"}`))
	})
	d, _ := c.Discover(context.Background())
	_, err := c.Refresh(context.Background(), d, "cid", "old")
	if err == nil || !strings.Contains(err.Error(), "invalid_grant") {
		t.Fatalf("reuse not reported as invalid_grant: %v", err)
	}
	if strings.Contains(err.Error(), "SECRET-TOKEN") {
		t.Fatalf("error leaks the proxy's description: %v", err)
	}
}

func TestRotationAnswerIsRequired(t *testing.T) {
	_, c := fakeProxy(t, nil, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"access_token":"a"}`)) // no refresh token: zero must not keep the old one
	})
	d, _ := c.Discover(context.Background())
	if _, err := c.Refresh(context.Background(), d, "cid", "old"); err == nil {
		t.Fatal("answer without a rotated refresh token accepted")
	}
}
