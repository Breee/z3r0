package core

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// ModelProviders are the providers zero can put behind the model proxy.
var ModelProviders = []string{"github_copilot", "openai", "anthropic", "openrouter"}

// KeyProviders need an API key; the value names the variable the proxy reads
// it from (ADR 0056).
var KeyProviders = map[string]string{
	"openai":     "OPENAI_API_KEY",
	"anthropic":  "ANTHROPIC_API_KEY",
	"openrouter": "OPENROUTER_API_KEY",
}

// ModelNameRe is what the name part of a model may look like. A "/" is allowed:
// LiteLLM ids such as ollama/llama3.2:3b have one (#207).
var ModelNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]*$`)

// ModelListed reports whether the default model m is a full name that the
// list names itself or covers with PROVIDER/*.
func ModelListed(m string, list []string) bool {
	prov, model, ok := strings.Cut(m, "/")
	if !ok || model == "*" || !ModelNameRe.MatchString(model) {
		return false
	}
	return slices.Contains(list, m) || slices.Contains(list, prov+"/*")
}

// Endpoint is the user's own LiteLLM behind the model proxy (ADR 0072). Its
// key is the command in provider_keys.<Name>.
type Endpoint struct {
	Name      string `yaml:"name"`
	BaseURL   string `yaml:"base_url"`
	AllowHTTP bool   `yaml:"allow_http,omitempty"`
}

var EndpointNameRe = regexp.MustCompile(`^[a-z0-9]{1,20}$`)

// Problem says why the endpoint cannot be used, or "".
func (e Endpoint) Problem() string {
	if !EndpointNameRe.MatchString(e.Name) || slices.Contains(ModelProviders, e.Name) {
		return fmt.Sprintf("endpoints: name %q: want [a-z0-9]{1,20} and no built-in provider", e.Name)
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
