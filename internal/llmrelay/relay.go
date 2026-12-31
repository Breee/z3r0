// Package llmrelay is zero's host-side relay to the external LiteLLM (ADR
// 0105, the model path). A sandbox calls the relay; the relay checks the call
// against the model routes and the sandbox's own key, then forwards it to the
// configured endpoint with the host's trust store. The sandbox never gets the
// endpoint's URL, its CA, or any key but its own.
//
// It follows the MCP relay (ADR 0098, internal/mcprelay): no redirects, no TLS
// skip, a request and response size limit, a time limit, and the upstream key
// never goes back to the sandbox. Streaming responses (SSE) are copied through
// as they arrive.
package llmrelay

import (
	"bytes"
	"crypto/subtle"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/model/litellm"
)

// maxBody bounds an upstream error body the relay discards. A streamed
// response is never buffered.
const maxBody = 1 << 20

// maxRequestBody bounds a request body. Agent requests are large: a long
// context (about 1M tokens is roughly 4 MiB of text) and images (base64 adds a
// third) run far past the 1 MiB of the MCP relay, which carries small JSON-RPC
// messages. 32 MiB covers a full long context with images and still stops an
// unbounded upload.
const maxRequestBody = 32 << 20

// Handler forwards the model routes of one sandbox to the endpoint.
type Handler struct {
	upstream *url.URL
	key      string
	client   *http.Client
}

// New returns a relay to the endpoint for one sandbox with its own key. The
// endpoint must be https, or http only for an endpoint the host itself serves
// (the caller decides; see Check). An empty key would match every request, so
// it is refused.
func New(endpoint string, key string) (*Handler, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("llmrelay: endpoint %q is not a URL", endpoint)
	}
	if key == "" {
		return nil, fmt.Errorf("llmrelay: the sandbox has no key")
	}
	return &Handler{upstream: u, key: key, client: &http.Client{
		Timeout: 10 * time.Minute, // a long completion may stream for minutes
		// A redirect would send the key to a host the endpoint did not name.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

// allowed reports whether method and path are exactly a model route. There is
// no normalisation to get wrong: a path with an encoded slash, a backslash, a
// double slash or a dot segment is not one of the routes and is refused.
func allowed(method, rawPath string) (string, bool) {
	if strings.ContainsAny(rawPath, "%\\") || strings.Contains(rawPath, "//") || strings.Contains(rawPath, "/.") {
		return "", false
	}
	for _, r := range litellm.Routes {
		if r.Method == method && r.Path == rawPath {
			return rawPath, true
		}
	}
	return "", false
}

// ServeHTTP checks the call, then forwards it. Nothing is sent upstream before
// the key and the route are both accepted.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(h.key)) != 1 {
		http.Error(w, "zero: the model key of this sandbox is not valid", http.StatusUnauthorized)
		return
	}
	path, ok := allowed(r.Method, r.URL.Path)
	if !ok {
		http.Error(w, "zero: not a model route of the AI model service: "+r.Method+" "+r.URL.Path, http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody+1))
	if err != nil || len(body) > maxRequestBody {
		http.Error(w, "request too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}
	up := *h.upstream
	up.Path = strings.TrimSuffix(up.Path, "/") + path
	up.RawQuery = r.URL.RawQuery
	req, err := http.NewRequestWithContext(r.Context(), r.Method, up.String(), bytes.NewReader(body))
	if err != nil {
		http.Error(w, "bad upstream request", http.StatusBadGateway)
		return
	}
	// The endpoint gets the sandbox's own key, the one the relay checked; no
	// other key or sign-in token is attached.
	req.Header.Set("Authorization", "Bearer "+h.key)
	for _, k := range []string{"Content-Type", "Accept"} {
		if v := r.Header.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := h.client.Do(req)
	if err != nil {
		http.Error(w, "upstream unreachable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		http.Error(w, "upstream redirect refused", http.StatusBadGateway)
		return
	}
	// An upstream error body is not relayed: it may echo the request's key.
	if resp.StatusCode >= 400 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		http.Error(w, fmt.Sprintf("upstream answered %d", resp.StatusCode), resp.StatusCode)
		return
	}
	for _, k := range []string{"Content-Type", "Cache-Control"} {
		if v := resp.Header.Get(k); v != "" {
			w.Header().Set(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	// Copy as it arrives: a streamed completion is not held until the end.
	fl, _ := w.(http.Flusher)
	rd := newRedactor(w, []byte(h.key))
	buf := make([]byte, 32<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if werr := rd.write(buf[:n]); werr != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
		}
		if rerr != nil {
			rd.flush()
			return
		}
	}
}

// redactor copies a response to the sandbox and replaces the upstream key with
// "[redacted]". The key can arrive split across reads, so after each read the
// output is redacted and only the tail that is a proper prefix of the key is
// held back, to be checked again with the next read. Everything else,
// including a complete SSE event, is written at once: a streamed token must
// not wait for the next read.
type redactor struct {
	w    io.Writer
	key  []byte
	hold []byte // redacted output held back: a possible start of the key
}

func newRedactor(w io.Writer, key []byte) *redactor {
	return &redactor{w: w, key: key}
}

// write redacts hold+p, writes all but the longest tail that is a proper
// prefix of the key. Redaction happens before the cut, so no whole key is ever
// split by it.
func (r *redactor) write(p []byte) error {
	out := bytes.ReplaceAll(append(r.hold, p...), r.key, []byte("[redacted]"))
	k := len(r.key) - 1
	if k > len(out) {
		k = len(out)
	}
	for ; k > 0; k-- {
		if bytes.Equal(out[len(out)-k:], r.key[:k]) {
			break
		}
	}
	cut := len(out) - k
	r.hold = append([]byte(nil), out[cut:]...)
	if cut == 0 {
		return nil
	}
	_, err := r.w.Write(out[:cut])
	return err
}

// flush writes what is held back at the end of the response.
func (r *redactor) flush() {
	if len(r.hold) > 0 {
		_, _ = r.w.Write(r.hold)
	}
	r.hold = nil
}
