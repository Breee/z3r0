// Package litellmauth is zero's native sign-in to an external LiteLLM (ADR
// 0105): PKCE in zero itself, no lite CLI. It runs the discovery checks of
// LiteLLM's "Native client contract" (docs.litellm.ai/docs/proxy/cli_sso):
// contract version, issuer and endpoints on the same origin as the endpoint
// the user gave, S256, the loopback redirect, state, and the resource. The
// token, register and revoke calls never follow a redirect.
package litellmauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ContractVersion is the discovery contract zero speaks (LiteLLM 1.99.0 and
// later serve it; PoC 58 checked 1.99.0 and 1.115.0).
const ContractVersion = 1

// Discovery is the document at /.well-known/litellm-cli-auth.
type Discovery struct {
	ContractVersion       int      `json:"contract_version"`
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	RevocationEndpoint    string   `json:"revocation_endpoint"`
	Resource              string   `json:"resource"`
	CodeChallengeMethods  []string `json:"code_challenge_methods_supported"`
	TokenEndpointAuthAlgs []string `json:"token_endpoint_auth_methods_supported"`
}

// Client talks to one LiteLLM endpoint. Its HTTP client never follows a
// redirect: a redirect on a call that carries a token would send it on.
type Client struct {
	Base string // https://llm.example.com, as the user gave it
	HTTP *http.Client
}

// New returns a client for base. base must be https, or http only on a
// loopback address (the stand-in in tests and a local proxy).
func New(base string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("litellm: %q is not a URL", base)
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback(u.Hostname())) {
		return nil, fmt.Errorf("litellm: %s must be https (http only on loopback)", base)
	}
	return &Client{Base: strings.TrimRight(base, "/"), HTTP: &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func loopback(h string) bool {
	ip := net.ParseIP(h)
	return h == "localhost" || (ip != nil && ip.IsLoopback())
}

func origin(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Scheme + "://" + p.Host
}

// Discover reads the document and checks it against the contract. Every
// endpoint must be on the origin the user gave; a document from another
// origin is refused (it would send the user's key or token there).
func (c *Client) Discover(ctx context.Context) (Discovery, error) {
	var d Discovery
	if err := c.get(ctx, c.Base+"/.well-known/litellm-cli-auth", &d); err != nil {
		return d, fmt.Errorf("litellm: discovery: %w", err)
	}
	if d.ContractVersion != ContractVersion {
		return d, fmt.Errorf("litellm: discovery contract %d, zero speaks %d; update LiteLLM or zero", d.ContractVersion, ContractVersion)
	}
	if d.Issuer != c.Base {
		return d, fmt.Errorf("litellm: discovery issuer %q is not the endpoint %q", d.Issuer, c.Base)
	}
	for name, e := range map[string]string{"authorization_endpoint": d.AuthorizationEndpoint, "token_endpoint": d.TokenEndpoint, "registration_endpoint": d.RegistrationEndpoint, "revocation_endpoint": d.RevocationEndpoint, "resource": d.Resource} {
		if e == "" || origin(e) != origin(c.Base) {
			return d, fmt.Errorf("litellm: discovery %s %q is not on %s", name, e, origin(c.Base))
		}
	}
	if !contains(d.CodeChallengeMethods, "S256") {
		return d, errors.New("litellm: discovery does not offer PKCE S256")
	}
	return d, nil
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// Verifier and Challenge are the PKCE pair (RFC 7636, S256).
func Verifier() (string, error) {
	b := make([]byte, 48)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func Challenge(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// Tokens is the answer of the token endpoint.
type Tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	UserID       string `json:"user_id"`
	UserRole     string `json:"user_role"`
}

// Exchange trades the code for tokens (no redirects followed).
func (c *Client) Exchange(ctx context.Context, d Discovery, clientID, redirect, code, verifier string) (Tokens, error) {
	return c.tokenCall(ctx, d, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect},
		"client_id": {clientID}, "code_verifier": {verifier}, "resource": {d.Resource},
	})
}

// Refresh trades a refresh token for new tokens. LiteLLM rotates the refresh
// token: the answer's refresh token replaces the one given, and the old one is
// refused from then on (PoC 58). The caller stores the new one before use.
func (c *Client) Refresh(ctx context.Context, d Discovery, clientID, refresh string) (Tokens, error) {
	return c.tokenCall(ctx, d, url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {refresh},
		"client_id": {clientID}, "resource": {d.Resource},
	})
}

func (c *Client) tokenCall(ctx context.Context, d Discovery, form url.Values) (Tokens, error) {
	var t Tokens
	if err := c.postForm(ctx, d.TokenEndpoint, form, &t); err != nil {
		return t, fmt.Errorf("litellm: token: %w", err)
	}
	if t.AccessToken == "" || t.RefreshToken == "" {
		return t, errors.New("litellm: token answer has no access and refresh token")
	}
	return t, nil
}

// Register makes the public client for this machine (token_endpoint_auth_method
// none, loopback redirect).
func (c *Client) Register(ctx context.Context, d Discovery, redirect string) (string, error) {
	body := map[string]any{
		"client_name": "zero", "redirect_uris": []string{redirect},
		"token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code", "refresh_token"},
		"response_types": []string{"code"},
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := c.postJSON(ctx, d.RegistrationEndpoint, body, &out); err != nil {
		return "", fmt.Errorf("litellm: register: %w", err)
	}
	if out.ClientID == "" {
		return "", errors.New("litellm: register gave no client id")
	}
	return out.ClientID, nil
}

// Revoke ends a refresh token at the proxy (logout, re-login).
func (c *Client) Revoke(ctx context.Context, d Discovery, token string) error {
	return c.postForm(ctx, d.RevocationEndpoint, url.Values{"token": {token}}, nil)
}

// AuthorizeURL is the browser's address for the sign-in.
func AuthorizeURL(d Discovery, clientID, redirect, state, challenge string) string {
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirect},
		"state": {state}, "code_challenge": {challenge}, "code_challenge_method": {"S256"},
		"resource": {d.Resource},
	}
	return d.AuthorizationEndpoint + "?" + q.Encode()
}

func (c *Client) get(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	return c.do(req, out)
}

func (c *Client) postForm(ctx context.Context, u string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.do(req, out)
}

func (c *Client) postJSON(ctx context.Context, u string, body any, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(string(b)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

// do sends the request and decodes a 2xx answer. An error names the status
// and the proxy's error code, never the request body (it holds the token).
func (c *Client) do(req *http.Request, out any) error {
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 == 3 {
		return fmt.Errorf("%s answered with a redirect (%s); zero does not follow it", req.URL.Path, resp.Status)
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s: %s %s", req.URL.Path, resp.Status, errorCode(raw))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("%s: answer is not JSON", req.URL.Path)
	}
	return nil
}

// errorCode is the OAuth error name of an answer, or "" (never the body).
func errorCode(raw []byte) string {
	var e struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	if s, ok := e.Error.(string); ok {
		return s
	}
	return ""
}
