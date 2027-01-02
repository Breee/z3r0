// Package mcprelay is zero's host-side MCP relay (ADR 0098, #419). A sandbox
// calls POST /mcp/<server> on the relay; the relay checks the call against the
// server's granted tool list, adds the server's token from the host
// environment and forwards it to the upstream. The sandbox never gets the
// upstream URL or the token, and its own Authorization header is dropped.
//
// Only JSON responses are relayed (no SSE). Methods outside the MCP calls the
// relay knows are refused; tools/call is allowed for granted tools only, and
// tools/list is cut down to the granted tools.
package mcprelay

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// Server is one upstream as the relay sees it. Token is read from the host
// environment when the relay starts; it is never written anywhere.
type Server struct {
	Name, URL string
	Tools     []string
	Token     string
}

// Servers builds the relay's servers from the workspace policy, reading each
// token from the environment variable it names. A missing variable is an error.
func Servers(list []core.MCPServer, getenv func(string) string) ([]Server, error) {
	var out []Server
	for _, m := range list {
		tok := getenv(m.TokenEnv)
		if tok == "" {
			return nil, fmt.Errorf("mcp server %s: environment variable %s is not set", m.Name, m.TokenEnv)
		}
		out = append(out, Server{Name: m.Name, URL: m.URL, Tools: slices.Clone(m.Tools), Token: tok})
	}
	return out, nil
}

// Handler serves the relay for the given servers.
type Handler struct {
	servers map[string]Server
	client  *http.Client
}

// New returns a relay for servers. Redirects are not followed: a redirect would
// send the token to a host the policy did not name.
func New(servers []Server) *Handler {
	for _, s := range servers {
		if s.Token == "" {
			// An empty token would make the redaction replace every byte.
			panic("mcprelay: server " + s.Name + " has no token")
		}
	}
	h := &Handler{servers: map[string]Server{}, client: &http.Client{
		Timeout:       60 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	for _, s := range servers {
		h.servers[s.Name] = s
	}
	return h
}

type rpc struct {
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	ID     json.RawMessage `json:"id"`
}

const maxBody = 1 << 20

// allowedMethods are the MCP calls a read-only client needs. Anything else
// (sampling, resources write paths, unknown methods) is refused here.
var allowedMethods = map[string]bool{
	"initialize": true, "notifications/initialized": true, "ping": true,
	"tools/list": true, "tools/call": true,
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name, ok := strings.CutPrefix(r.URL.Path, "/mcp/")
	s, found := h.servers[name]
	if !ok || !found {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "only POST", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		http.Error(w, "request too large or unreadable", http.StatusRequestEntityTooLarge)
		return
	}
	var msg rpc
	if err := json.Unmarshal(body, &msg); err != nil {
		http.Error(w, "not a JSON-RPC message", http.StatusBadRequest)
		return
	}
	if !allowedMethods[msg.Method] {
		http.Error(w, "method not allowed by zero's MCP relay: "+msg.Method, http.StatusForbidden)
		return
	}
	if msg.Method == "tools/call" {
		var p struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(msg.Params, &p)
		if !slices.Contains(s.Tools, p.Name) {
			http.Error(w, "tool not granted to this workspace: "+p.Name, http.StatusForbidden)
			return
		}
	}
	h.forward(w, r, s, body, msg)
}

func (h *Handler) forward(w http.ResponseWriter, r *http.Request, s Server, body []byte, msg rpc) {
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, s.URL, bytes.NewReader(body))
	if err != nil {
		http.Error(w, "bad upstream request", http.StatusBadGateway)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+s.Token)
	// Read-only is a second layer behind the token's own rights (ADR 0098 rule 5).
	// Set here, never taken from the sandbox.
	req.Header.Set("X-Gitlab-Mcp-Server-Read-Only", "true")
	if v := r.Header.Get("MCP-Protocol-Version"); v != "" {
		req.Header.Set("MCP-Protocol-Version", v)
	}
	if v := r.Header.Get("Mcp-Session-Id"); v != "" {
		req.Header.Set("Mcp-Session-Id", v)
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
	// An upstream error body is not relayed: it may echo the request's
	// Authorization header. The sandbox gets the status and a fixed text.
	if resp.StatusCode >= 400 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBody))
		http.Error(w, fmt.Sprintf("upstream answered %d", resp.StatusCode), resp.StatusCode)
		return
	}
	// A streamable-HTTP server may answer as one SSE event; the sandbox gets the
	// JSON of that event, not the stream framing.
	ctype := resp.Header.Get("Content-Type")
	rbody := resp.Body
	if strings.HasPrefix(ctype, "text/event-stream") {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
		if err != nil || len(raw) > maxBody {
			http.Error(w, "upstream response too large", http.StatusBadGateway)
			return
		}
		js, ok := sseJSON(raw)
		if !ok {
			http.Error(w, "upstream response type not relayed", http.StatusBadGateway)
			return
		}
		ctype = "application/json"
		rbody = io.NopCloser(bytes.NewReader(js))
	}
	if !strings.HasPrefix(ctype, "application/json") && resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusNoContent {
		http.Error(w, "upstream response type not relayed", http.StatusBadGateway)
		return
	}
	out, err := io.ReadAll(io.LimitReader(rbody, maxBody+1))
	if err != nil || len(out) > maxBody {
		http.Error(w, "upstream response too large", http.StatusBadGateway)
		return
	}
	// The session id goes back so the sandbox can keep its MCP session.
	if sid := resp.Header.Get("Mcp-Session-Id"); sid != "" {
		w.Header().Set("Mcp-Session-Id", sid)
	}
	// The host token never goes back to the sandbox, even if the upstream echoes it.
	out = bytes.ReplaceAll(out, []byte(s.Token), []byte("[redacted]"))
	// Any tools/list body is filtered whatever the status: a non-200 answer
	// with a list must not show ungranted tool names (fail closed).
	if msg.Method == "tools/list" && len(out) > 0 {
		out = filterTools(out, s.Tools)
	}
	if ctype != "" {
		w.Header().Set("Content-Type", ctype)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(out)
}

// filterTools keeps only the granted tools in a tools/list result. An answer it
// cannot read is replaced by an empty list (fail closed).
func filterTools(raw []byte, granted []string) []byte {
	var env map[string]json.RawMessage
	if json.Unmarshal(raw, &env) != nil {
		return []byte(`{"jsonrpc":"2.0","result":{"tools":[]}}`)
	}
	var res struct {
		Tools []json.RawMessage `json:"tools"`
	}
	if json.Unmarshal(env["result"], &res) != nil {
		return []byte(`{"jsonrpc":"2.0","result":{"tools":[]}}`)
	}
	keep := []json.RawMessage{}
	for _, t := range res.Tools {
		var n struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(t, &n) == nil && slices.Contains(granted, n.Name) {
			keep = append(keep, t)
		}
	}
	res2, _ := json.Marshal(map[string]any{"tools": keep})
	env["result"] = res2
	out, _ := json.Marshal(env)
	return out
}

// sseJSON returns the JSON of the first `data:` event in an SSE body. Only
// one JSON-RPC answer per request is relayed; any other framing is refused.
func sseJSON(raw []byte) ([]byte, bool) {
	for _, line := range strings.Split(string(raw), "\n") {
		if d, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), "data:"); ok {
			d = strings.TrimSpace(d)
			if json.Valid([]byte(d)) {
				return []byte(d), true
			}
		}
	}
	return nil, false
}
