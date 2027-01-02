// Package mcpauth is zero's MCP sign-in to a GitLab host (ADR 0110): OAuth
// 2.1 as MCP clients do it (RFC 8414 discovery, RFC 7591 dynamic registration,
// PKCE S256, resource indicator RFC 8707, scope mcp). It is separate from the
// glab sign-in (ADR 0038): its own token, its own keyring item. The relay never
// reads the glab token, and glab never reads this one.
//
// Secrets: only the refresh token is stored (OS keyring, no file fallback).
// The access token lives for one call. Refresh runs under the same
// cross-process lock as the LiteLLM sign-in (ADR 0105).
package mcpauth

import (
	"bufio"
	"context"
	"crypto/rand"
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

	"github.com/Breee/z3r0/internal/model/litellmauth"
)

// Scope is the OAuth scope the GitLab MCP endpoint accepts (ADR 0098 finding 3).
const Scope = "mcp"

// Service is the keyring service of the MCP sign-in; account is the host.
const Service = "zero-mcp-gitlab"

// Keyring access. Variables so tests answer them without a keyring.
var (
	kSet   = litellmauth.KeyringSet
	kGet   = litellmauth.KeyringGet
	kClear = litellmauth.KeyringClear
	lock   = litellmauth.Lock
)

// Discovery is the authorization server metadata (RFC 8414) zero uses.
type Discovery struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	RegistrationEndpoint  string   `json:"registration_endpoint"`
	RevocationEndpoint    string   `json:"revocation_endpoint"`
	CodeChallengeMethods  []string `json:"code_challenge_methods_supported"`
}

// Session is what zero keeps for the MCP sign-in of one host. The issuer and
// token endpoint are stored at login; a refresh that finds other ones is refused.
type Session struct {
	Host               string `json:"host"`
	Issuer             string `json:"issuer"`
	TokenEndpoint      string `json:"token_endpoint"`
	RevocationEndpoint string `json:"revocation_endpoint"`
	ClientID           string `json:"client_id"`
	RefreshToken       string `json:"refresh_token"`
}

// Client talks to one host. Base is https://<host> (http only on loopback,
// for tests). Its HTTP client never follows a redirect: a token must not
// be sent to a place the user did not name.
type Client struct {
	Base     string
	Resource string
	HTTP     *http.Client
}

// New returns a client for host. host is a plain host name (optionally with a port).
func New(host string) (*Client, error) {
	return NewAt("https://"+host, nil)
}

// NewAt returns a client for an explicit base URL. hc nil means the default client.
func NewAt(base string, hc *http.Client) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Path != "" {
		return nil, fmt.Errorf("mcp sign-in: %q is not a host base URL", base)
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")) {
		return nil, fmt.Errorf("mcp sign-in: %q must be https", base)
	}
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	b := strings.TrimRight(base, "/")
	return &Client{Base: b, Resource: b + "/api/v4/mcp", HTTP: hc}, nil
}

func origin(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Scheme + "://" + p.Host
}

// Discover reads the metadata and the protected-resource metadata and checks
// them: the issuer is the host the user named, every endpoint is on that
// origin, S256 is offered, and the resource is the MCP endpoint of that host.
// A host that does not offer MCP OAuth fails here with the reason.
func (c *Client) Discover(ctx context.Context) (Discovery, error) {
	var d Discovery
	if err := c.get(ctx, c.Base+"/.well-known/oauth-authorization-server", &d); err != nil {
		return d, fmt.Errorf("MCP OAuth discovery: %w", err)
	}
	if d.Issuer != c.Base {
		return d, fmt.Errorf("MCP OAuth issuer %q is not the host %q", d.Issuer, c.Base)
	}
	for name, e := range map[string]string{"authorization_endpoint": d.AuthorizationEndpoint, "token_endpoint": d.TokenEndpoint, "registration_endpoint": d.RegistrationEndpoint, "revocation_endpoint": d.RevocationEndpoint} {
		if e == "" || origin(e) != origin(c.Base) {
			return d, fmt.Errorf("MCP OAuth %s %q is not on %s", name, e, origin(c.Base))
		}
	}
	if !contains(d.CodeChallengeMethods, "S256") {
		return d, errors.New("MCP OAuth does not offer PKCE S256")
	}
	var pr struct {
		Resource             string   `json:"resource"`
		AuthorizationServers []string `json:"authorization_servers"`
	}
	if err := c.get(ctx, c.Base+"/.well-known/oauth-protected-resource/api/v4/mcp", &pr); err != nil {
		return d, fmt.Errorf("MCP protected-resource metadata: %w", err)
	}
	if pr.Resource != c.Resource || !contains(pr.AuthorizationServers, c.Base) {
		return d, fmt.Errorf("MCP resource %q does not name %s as its server", pr.Resource, c.Resource)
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

// Login runs the sign-in: discovery, registration (or clientID when given),
// the browser on a loopback redirect, and the paste fallback: the address the
// browser ends on can be pasted from in (for a host where 127.0.0.1 cannot
// be reached). The refresh token is stored before Login returns.
func (c *Client) Login(ctx context.Context, clientID string, in io.Reader, out io.Writer) (Session, error) {
	d, err := c.Discover(ctx)
	if err != nil {
		return Session{}, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Session{}, fmt.Errorf("no loopback port for the sign-in: %w", err)
	}
	defer ln.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d/callback", ln.Addr().(*net.TCPAddr).Port)
	if clientID == "" {
		if clientID, err = c.register(ctx, d, redirect); err != nil {
			return Session{}, err
		}
	}
	ver, err := litellmauth.Verifier()
	if err != nil {
		return Session{}, err
	}
	state := random()
	auth := authorizeURL(d, clientID, redirect, state, litellmauth.Challenge(ver), c.Resource)
	fmt.Fprintf(out, "open this address to sign in to MCP:\n%s\n", auth)
	fmt.Fprintln(out, "if the browser cannot reach this machine, paste the address it ends on here and press Enter:")

	code, err := c.waitCode(ctx, ln, in, state)
	if err != nil {
		return Session{}, err
	}
	t, err := c.exchange(ctx, d, clientID, redirect, code, ver)
	if err != nil {
		return Session{}, err
	}
	s := Session{Host: c.hostName(), Issuer: d.Issuer, TokenEndpoint: d.TokenEndpoint, RevocationEndpoint: d.RevocationEndpoint, ClientID: clientID, RefreshToken: t.RefreshToken}
	if err := save(s); err != nil {
		return Session{}, err
	}
	return s, nil
}

func (c *Client) hostName() string {
	return strings.TrimPrefix(strings.TrimPrefix(c.Base, "https://"), "http://")
}

// waitCode returns the code from the first of: the loopback callback, or a
// pasted address. Both must carry the same state; anything else is refused.
func (c *Client) waitCode(ctx context.Context, ln net.Listener, in io.Reader, state string) (string, error) {
	type res struct {
		code string
		err  error
	}
	ch := make(chan res, 2)
	mux := http.NewServeMux()
	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		code, err := checkCallback(r.URL.Query(), state)
		if err != nil {
			http.Error(w, "sign-in not recognised", http.StatusBadRequest)
			ch <- res{err: err}
			return
		}
		w.Write([]byte("signed in to MCP; you can close this tab\n"))
		ch <- res{code: code}
	})
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()
	if in != nil {
		go func() {
			line, err := bufio.NewReader(in).ReadString('\n')
			if err != nil && line == "" {
				return
			}
			u, perr := url.Parse(strings.TrimSpace(line))
			if perr != nil {
				ch <- res{err: errors.New("the pasted address is not a URL")}
				return
			}
			code, cerr := checkCallback(u.Query(), state)
			ch <- res{code: code, err: cerr}
		}()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	select {
	case r := <-ch:
		return r.code, r.err
	case <-ctx.Done():
		return "", errors.New("MCP sign-in not finished in 5 minutes")
	}
}

func checkCallback(q url.Values, state string) (string, error) {
	if q.Get("state") != state {
		return "", errors.New("MCP sign-in: state does not match; the sign-in was not started by this command")
	}
	if e := q.Get("error"); e != "" {
		return "", fmt.Errorf("MCP sign-in refused: %s", e)
	}
	if q.Get("code") == "" {
		return "", errors.New("MCP sign-in gave no code")
	}
	return q.Get("code"), nil
}

// Access returns a fresh access token for the host's MCP sign-in. It holds the
// cross-process lock, checks that the issuer and token endpoint are the ones
// stored at login, refreshes, and stores the rotated refresh token before it
// returns the access token.
func (c *Client) Access(ctx context.Context, dir string) (string, error) {
	unlock, err := lock(dir, c.hostName())
	if err != nil {
		return "", err
	}
	defer unlock()
	s, err := Load(c.hostName())
	if err != nil {
		return "", err
	}
	d, err := c.Discover(ctx)
	if err != nil {
		return "", err
	}
	if d.Issuer != s.Issuer || d.TokenEndpoint != s.TokenEndpoint {
		return "", fmt.Errorf("MCP issuer or token endpoint for %s changed since sign-in; refused. Sign in again: zero auth login %s --hostname %s", c.hostName(), "gitlab", c.hostName())
	}
	t, err := c.refresh(ctx, d, s.ClientID, s.RefreshToken)
	if err != nil {
		if strings.Contains(err.Error(), "invalid_grant") {
			_ = kClear(Service, c.hostName())
			return "", fmt.Errorf("MCP sign-in for %s has ended; sign in again: zero auth login gitlab --hostname %s", c.hostName(), c.hostName())
		}
		return "", err
	}
	s.RefreshToken = t.RefreshToken
	if err := save(s); err != nil {
		return "", fmt.Errorf("store the rotated MCP token: %w", err)
	}
	return t.AccessToken, nil
}

// Logout revokes the refresh token at the host (best effort) and removes it
// from the keyring. A failed revoke still removes the local copy.
func (c *Client) Logout(ctx context.Context) error {
	s, err := Load(c.hostName())
	if err != nil {
		return nil
	}
	var rerr error
	if s.RevocationEndpoint != "" {
		form := url.Values{"token": {s.RefreshToken}, "client_id": {s.ClientID}}
		rerr = c.postForm(ctx, s.RevocationEndpoint, form, nil)
	}
	if err := kClear(Service, c.hostName()); err != nil {
		return fmt.Errorf("the keyring did not clear the MCP sign-in: %w", err)
	}
	if rerr != nil {
		return fmt.Errorf("signed out locally, but the host did not confirm the revoke: %w", rerr)
	}
	return nil
}

// Load reads the stored MCP session of host from the keyring.
func Load(host string) (Session, error) {
	var s Session
	raw, err := kGet(Service, host)
	if err != nil {
		return s, fmt.Errorf("no MCP sign-in for %s (%w); sign in: zero auth login gitlab --hostname %s", host, err, host)
	}
	if err := json.Unmarshal([]byte(raw), &s); err != nil || s.RefreshToken == "" {
		return Session{}, fmt.Errorf("stored MCP sign-in for %s is unreadable; sign in again: zero auth login gitlab --hostname %s", host, host)
	}
	return s, nil
}

// Status is nil when the host has a stored MCP sign-in.
func Status(host string) error {
	_, err := Load(host)
	return err
}

func save(s Session) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := kSet(Service, s.Host, "zero MCP sign-in "+s.Host, string(b)); err != nil {
		return fmt.Errorf("the keyring is not reachable (secret-tool, from libsecret-tools, needs a running secret service): %w", err)
	}
	return nil
}

func (c *Client) register(ctx context.Context, d Discovery, redirect string) (string, error) {
	body := map[string]any{
		"client_name": "zero", "redirect_uris": []string{redirect},
		"token_endpoint_auth_method": "none", "grant_types": []string{"authorization_code", "refresh_token"},
		"response_types": []string{"code"}, "scope": Scope,
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := c.postJSON(ctx, d.RegistrationEndpoint, body, &out); err != nil {
		return "", fmt.Errorf("MCP register: %w", err)
	}
	if out.ClientID == "" {
		return "", errors.New("MCP register gave no client id")
	}
	return out.ClientID, nil
}

type tokens struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

func (c *Client) exchange(ctx context.Context, d Discovery, clientID, redirect, code, verifier string) (tokens, error) {
	return c.tokenCall(ctx, d.TokenEndpoint, url.Values{
		"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect},
		"client_id": {clientID}, "code_verifier": {verifier}, "resource": {c.Resource},
	})
}

func (c *Client) refresh(ctx context.Context, d Discovery, clientID, refresh string) (tokens, error) {
	return c.tokenCall(ctx, d.TokenEndpoint, url.Values{
		"grant_type": {"refresh_token"}, "refresh_token": {refresh},
		"client_id": {clientID}, "resource": {c.Resource},
	})
}

func (c *Client) tokenCall(ctx context.Context, u string, form url.Values) (tokens, error) {
	var t tokens
	if err := c.postForm(ctx, u, form, &t); err != nil {
		return t, fmt.Errorf("MCP token: %w", err)
	}
	if t.AccessToken == "" || t.RefreshToken == "" {
		return t, errors.New("MCP token answer has no access and refresh token")
	}
	return t, nil
}

// AuthorizeURL is the browser's address for the sign-in (scope mcp, S256, resource).
func authorizeURL(d Discovery, clientID, redirect, state, challenge, resource string) string {
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirect},
		"scope": {Scope}, "state": {state}, "code_challenge": {challenge}, "code_challenge_method": {"S256"},
		"resource": {resource},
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

// do sends the request and decodes a 2xx answer. Errors name the status and
// the OAuth error code, never the body (it can hold a token).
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

func random() string {
	b := make([]byte, 16)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
