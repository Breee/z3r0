package core

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
)

// ModelNameRe is what a model id may look like: a LiteLLM model name, which
// may carry "/" (ollama/llama3.2:3b) or none (economy). zero never reads a
// provider out of it; the proxy decides what exists (ADR 0105).
var ModelNameRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._:-]*(/[A-Za-z0-9._:-]+)*)?$`)

// LiteLLMSpecialModels are the values LiteLLM reads as a grant rather than a
// name (SpecialModelNames in its proxy types, v1.115.0). A key with one of them
// reaches every model of the user or the proxy (all-proxy-models,
// all-team-models) or none (no-default-models), so zero refuses them in
// models: and at mint (ADR 0105). An empty models list is the same widening.
var LiteLLMSpecialModels = []string{"all-team-models", "all-proxy-models", "no-default-models"}

// Endpoint is the user's own LiteLLM behind the model proxy (ADR 0072). Its
// key comes from the sign-in to that LiteLLM (ADR 0105).
type Endpoint struct {
	Name      string `yaml:"name"`
	BaseURL   string `yaml:"base_url"`
	AllowHTTP bool   `yaml:"allow_http,omitempty"`
}

var EndpointNameRe = regexp.MustCompile(`^[a-z0-9]{1,20}$`)

// Problem says why the endpoint cannot be used, or "".
func (e Endpoint) Problem() string {
	if !EndpointNameRe.MatchString(e.Name) {
		return fmt.Sprintf("endpoints: name %q: want [a-z0-9]{1,20}", e.Name)
	}
	u, err := url.Parse(e.BaseURL)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Sprintf("endpoints.%s: base_url %q: want https://HOST[:PORT][/PATH]", e.Name, e.BaseURL)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && e.AllowHTTP:
	case u.Scheme == "http":
		return fmt.Sprintf("endpoints.%s: base_url is plain http; the key would cross the network readable. Use https, or set allow_http: true if you decide to (ADR 0072)", e.Name)
	default:
		return fmt.Sprintf("endpoints.%s: base_url %q: want https://", e.Name, e.BaseURL)
	}
	h := u.Hostname()
	if ip := net.ParseIP(h); h == "localhost" || ip != nil && ip.IsLoopback() {
		return fmt.Sprintf("endpoints.%s: base_url %q is a loopback address; the model proxy runs in a container where it names the container itself (ADR 0072)", e.Name, e.BaseURL)
	}
	return ""
}

// CheckLiteLLMURL says why v cannot be the external LiteLLM URL, or nil. The
// sandbox key crosses to it, so it is https, or http to a loopback host, with
// no userinfo, query or fragment. Set time and use time both call it.
func CheckLiteLLMURL(v string) error {
	u, err := url.Parse(v)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("litellm %q: want https://HOST[:PORT][/PATH]", v)
	}
	h := u.Hostname()
	if ip := net.ParseIP(h); u.Scheme == "https" || u.Scheme == "http" && (h == "localhost" || ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("litellm %q: want https://, or http:// to a loopback host", v)
}
