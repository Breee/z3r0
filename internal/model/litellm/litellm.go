package litellm

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

//go:embed parts/compose.yaml
var ComposeYAML []byte

// KeyType describes the sandbox credential that carries a model proxy key
// (ADR 0049, PoC 20). The sandbox's models rule binds it to the proxy only.
func KeyType() core.CredentialType {
	return core.CredentialType{
		ID:                    "zero-model-key",
		DisplayName:           "zero model proxy key",
		Description:           "Key of one sandbox at zero's model proxy",
		Category:              "inference",
		Name:                  "key",
		CredentialDescription: "Model proxy key",
		Env:                   []string{KeyEnv},
		Auth:                  "bearer",
		Header:                "authorization",
	}
}

// GrantType describes the same access without a stored key (ADR 0068): the
// sandbox supervisor proves its identity at tokenEndpoint and gets the key
// per request. It applies to the proxy's address and routes only.
func GrantType(tokenEndpoint, audience string, binaries []string) core.CredentialType {
	return core.CredentialType{
		ID:                    "zero-model-grant",
		DisplayName:           "zero model proxy key by identity",
		Description:           "Key of one sandbox at zero's model proxy, granted per request to the sandbox's identity",
		Category:              "inference",
		Name:                  "access_token",
		CredentialDescription: "Model proxy key",
		Auth:                  "bearer",
		Header:                "Authorization",
		Binaries:              binaries,
		Grant:                 &core.TokenGrant{TokenEndpoint: tokenEndpoint, Audience: audience, Endpoints: []core.GrantEndpoint{{Host: core.SandboxHost, Port: Port, Rules: Routes}}},
	}
}

const (
	Port    = 18096
	Rule    = "models"
	KeyEnv  = "LLM_API_KEY"
	User    = "default_user_id" // the proxy's admin, who connects the providers
	Project = "zero-parts"
)

func PartsDir() string { return filepath.Join(core.StateRoot(), "parts") }

func URL() string { return fmt.Sprintf("http://127.0.0.1:%d", Port) }

// Host is the proxy's address on this machine, for the UI's reverse proxy.
func Host() string { return fmt.Sprintf("127.0.0.1:%d", Port) }

// OpencodeID is the opencode provider id of the proxy; models are written as
// OpencodeID + "/" + model.
const OpencodeID = "llm"

// BaseURL is the proxy's address as seen from the sandbox through host (the
// gate host for the tool endpoint, the sandbox host for model clients).
func BaseURL(host string) string { return fmt.Sprintf("http://%s:%d", host, Port) }

// Compose is the compose command for the opt-in parts (ADR 0051, 0100):
// docker compose when it runs, else podman compose, else docker compose so
// that the error names it. ZERO_COMPOSE overrides it.
func Compose() []string {
	if v := strings.Fields(os.Getenv("ZERO_COMPOSE")); len(v) > 0 {
		return v
	}
	// Docker counts only when its daemon answers to this user: a compose
	// plugin without a daemon (or without the docker group) does not run.
	// A docker client on podman's socket is podman, not Docker.
	if !strings.Contains(os.Getenv("DOCKER_HOST"), "podman") {
		if _, err := core.Sh("docker", "info"); err == nil {
			if _, err := core.Sh("docker", "compose", "version"); err == nil {
				return []string{"docker", "compose"}
			}
		}
	}
	if _, err := podmanRemote("compose", "version"); err == nil {
		return []string{"podman", "compose"}
	}
	return []string{"docker", "compose"}
}

// newestID is the last container ID of podman's list, sorted oldest first:
// the one created last. Empty when the list is empty.
func newestID(out string) string {
	ids := strings.Fields(out)
	if len(ids) == 0 {
		return ""
	}
	return ids[len(ids)-1]
}

// podmanRemote runs podman through the login user's podman API socket, not
// as a local rootless child. zero-cp's unit sets RestrictNamespaces=yes (C75),
// so a local rootless podman fails there ("cannot set user namespace"); the
// socket is served by the user's podman service and is not affected.
func podmanRemote(args ...string) (string, error) {
	out, err := core.Sh("podman", append([]string{"--remote", "--url", podmanSocket()}, args...)...)
	if err != nil && !core.FileExists(strings.TrimPrefix(podmanSocket(), "unix://")) {
		return out, fmt.Errorf("podman's socket is not running; start it: systemctl --user enable --now podman.socket")
	}
	return out, err
}

// podmanSocket is the user's podman API socket: $XDG_RUNTIME_DIR/podman/podman.sock.
func podmanSocket() string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		dir = fmt.Sprintf("/run/user/%d", os.Getuid())
	}
	return "unix://" + filepath.Join(dir, "podman", "podman.sock")
}

// podmanParts says whether the compose command is podman's: then zero runs
// the health check of the database itself (ADR 0100, C58).
func podmanParts(c []string) bool { return len(c) > 0 && c[0] == "podman" }

// waitDB runs the database's health check until it passes (ADR 0100, C58):
// podman does not run it by itself. Each attempt takes the newest container
// of the service (compose may have created an older one that never ran); a
// container compose left created or exited is started, then checked once it
// runs. The check is the one in compose.yaml. Every podman call goes through
// the user's socket (C75); the last error is kept for the message.
func waitDB(dir string) error {
	var last error
	for i := 0; i < 60; i++ {
		id, state, err := newestDB()
		if err != nil {
			last = err
		} else if id != "" {
			if state == "created" || state == "exited" {
				if _, err := podmanRemote("start", id); err != nil {
					last = err
				}
			} else if state == "running" {
				if _, err := podmanRemote("healthcheck", "run", id); err == nil {
					return nil
				} else {
					last = err
				}
			}
		} else {
			last = errors.New("no database container yet")
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("model proxy: database not healthy after 2 minutes (last error: %v); check: podman compose -p %s logs models-db", last, Project)
}

// newestDB is the ID and state of the newest container of the database
// service, in any state; "" while there is none. Errors are returned, not
// swallowed.
func newestDB() (string, string, error) {
	out, err := podmanRemote("ps", "-a", "-q", "--sort", "created", "--filter", "label=com.docker.compose.project="+Project, "--filter", "label=com.docker.compose.service=models-db")
	if err != nil {
		return "", "", err
	}
	id := newestID(out)
	if id == "" {
		return "", "", nil
	}
	state, err := podmanRemote("inspect", "--format", "{{.State.Status}}", id)
	if err != nil {
		return "", "", err
	}
	return id, strings.TrimSpace(state), nil
}

// ComposeProblem says why the compose command of the parts does not run.
func ComposeProblem() string {
	c := Compose()
	probe := core.Sh
	if podmanParts(c) {
		probe = func(_ string, a ...string) (string, error) { return podmanRemote(a...) }
	}
	if _, err := probe(c[0], append(c[1:], "version")...); err != nil {
		return fmt.Sprintf("%s does not run (%s); the model proxy needs a compose command: Docker with its compose plugin (a user who may use it) or podman compose; or name one in ZERO_COMPOSE", strings.Join(c, " "), core.Clean(strings.SplitN(err.Error(), "\n", 2)[0]))
	}
	return ""
}

// Config is the proxy's config file for the given providers.
func Config(providers []string, entries []MCPEntry, eps ...EndpointModels) string {
	var b strings.Builder
	b.WriteString("# Written by zero; change providers in zero's config.\nmodel_list:\n")
	creds := ""
	for _, p := range providers {
		if p == "github_copilot" {
			b.WriteString("  - model_name: \"github_copilot/*\"\n    litellm_params:\n      model: \"github_copilot/*\"\n      litellm_credential_name: github-copilot\n      github_copilot_auth_type: per_user_oauth\n")
			creds += "  - credential_name: github-copilot\n    credential_values:\n      github_copilot_auth_type: per_user_oauth\n    credential_info:\n      custom_llm_provider: github_copilot\n"
		}
		if env, ok := core.KeyProviders[p]; ok {
			fmt.Fprintf(&b, "  - model_name: \"%s/*\"\n    litellm_params:\n      model: \"%s/*\"\n      api_key: os.environ/%s\n", p, p, env)
		}
	}
	// One entry per model of the user's endpoint: a wildcard entry serves
	// nothing, and a key's wildcard lists nothing (PoC 46, ADR 0072).
	for _, e := range eps {
		for _, id := range e.IDs {
			fmt.Fprintf(&b, "  - model_name: %q\n    litellm_params:\n      model: %q\n      api_base: %q\n      api_key: os.environ/%s\n", e.Name+"/"+id, "litellm_proxy/"+id, e.BaseURL, EndpointEnv(e.Name))
		}
	}
	if creds != "" {
		b.WriteString("credential_list:\n" + creds)
	}
	b.WriteString("general_settings:\n  master_key: os.environ/LITELLM_MASTER_KEY\n  require_key_mcp_access_defined: true\nlitellm_settings:\n  telemetry: false\n  check_provider_endpoint: true\n")
	b.WriteString(MCPConfig(entries))
	return b.String()
}

func SecretFile(path string) (string, error) {
	if b, err := os.ReadFile(path); err == nil && len(bytes.TrimSpace(b)) > 0 {
		return strings.TrimSpace(string(b)), nil
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	v := "sk-" + hex.EncodeToString(raw)
	return v, os.WriteFile(path, []byte(v+"\n"), 0o600)
}

func MasterKey() (string, error) { return SecretFile(filepath.Join(PartsDir(), "models.key")) }

func Healthy() bool {
	c := http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get(URL() + "/health/liveliness")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

// Start writes the Compose and config files and starts the proxy;
// a changed config restarts it.
func Start(out io.Writer, providers []string, keyCmds map[string]string, endpoints []core.Endpoint) error {
	dir := PartsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// One zero at a time sets the parts up: two would write two master keys.
	lf, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lf.Close()
	if err := syscall.Flock(int(lf.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	key, err := MasterKey()
	if err != nil {
		return err
	}
	pg, err := SecretFile(filepath.Join(dir, "models-db.key"))
	if err != nil {
		return err
	}
	entries, err := MCPEntries()
	if err != nil {
		return err
	}
	// The key goes to base_url: an endpoint the user has not approved gets no
	// key and no request, whoever started the proxy (ADR 0096).
	if err := checkEndpointApproval(endpoints); err != nil {
		return err
	}
	keys, err := ProviderKeys(keyCmds)
	if err != nil {
		return err
	}
	var eps []EndpointModels
	for _, e := range endpoints {
		ids, err := EndpointIDs(e, keys[e.Name])
		if err != nil {
			return err
		}
		eps = append(eps, EndpointModels{Endpoint: e, IDs: ids})
	}
	cfg, env, compose := Config(providers, entries, eps...), MCPEnv(entries), ComposeFor(endpoints)
	sum := KeysSum(keys)
	oldSum, _ := os.ReadFile(filepath.Join(dir, "keys.sha"))
	old, _ := os.ReadFile(filepath.Join(dir, "litellm.yaml"))
	oldCompose, _ := os.ReadFile(filepath.Join(dir, "compose.yaml"))
	oldEnv, _ := os.ReadFile(filepath.Join(dir, "mcp.env"))
	same := string(old) == cfg && bytes.Equal(oldCompose, compose) && string(oldEnv) == env && string(oldSum) == sum
	if same && Healthy() {
		return nil
	}
	if err := os.WriteFile(filepath.Join(dir, "compose.yaml"), compose, 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "litellm.yaml"), []byte(cfg), 0o644); err != nil {
		return err
	}
	// The tool tokens of the MCP entries; only this file holds them.
	os.Remove(filepath.Join(dir, "mcp.env"))
	if err := os.WriteFile(filepath.Join(dir, "mcp.env"), []byte(env), 0o600); err != nil {
		return err
	}
	// Written only once the proxy answers with these keys; until then a
	// failed start is tried again at the next zero up.
	os.Remove(filepath.Join(dir, "keys.sha"))
	c := Compose()
	if err := checkFreeSpace(out, c); err != nil {
		return err
	}
	fmt.Fprintf(out, "model proxy: starting (LiteLLM on 127.0.0.1:%d)\n", Port)
	cmdEnv := append(os.Environ(), "ZERO_MODELS_KEY="+key, "ZERO_MODELS_DB_PASSWORD="+pg)
	if podmanParts(c) {
		cmdEnv = append(cmdEnv, "CONTAINER_HOST="+podmanSocket())
	}
	for p, v := range keys {
		cmdEnv = append(cmdEnv, "ZERO_KEY_"+strings.ToUpper(p)+"="+v)
	}
	file := filepath.Join(dir, "compose.yaml")
	// A compose run that does not finish (a pull that stalls, a wait on a
	// health check that never reports) is stopped, not left to hang zero up.
	// The output is shown as it comes (a pull can take minutes) and kept for
	// the error. The whole process group is killed at the deadline: a child
	// that holds the pipe must not keep the run waiting past it.
	run := func(args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), ComposeTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, c[0], append(c[1:], append([]string{"-p", Project, "-f", file}, args...)...)...)
		cmd.Env = cmdEnv
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		cmd.WaitDelay = 5 * time.Second
		var buf bytes.Buffer
		cmd.Stdout = io.MultiWriter(&buf, out)
		cmd.Stderr = cmd.Stdout
		err := cmd.Run()
		if ctx.Err() != nil {
			err = fmt.Errorf("stopped after %s (compose did not finish; check the pull and the network): %w", ComposeTimeout, ctx.Err())
		}
		return buf.Bytes(), err
	}
	if podmanParts(c) {
		// podman does not wait for the database's health check (ADR 0100):
		// start it, run its check, then the rest of the profile.
		if b, err := run("--profile", "models", "up", "-d", "models-db"); err != nil {
			return fmt.Errorf("model proxy: %s failed: %v\n%s", strings.Join(c, " "), err, core.Clean(string(b)))
		}
		if err := waitDB(dir); err != nil {
			return err
		}
	}
	upArgs := []string{"--profile", "models", "up", "-d"}
	if !same {
		upArgs = append(upArgs, "--force-recreate")
	}
	if podmanParts(c) {
		// The database is already healthy (waitDB ran its check); podman
		// does not report health to compose, so do not wait on it again.
		upArgs = append(upArgs, "--no-deps")
	}
	if b, err := run(upArgs...); err != nil {
		return fmt.Errorf("model proxy: %s failed: %v\n%s", strings.Join(c, " "), err, core.Clean(string(b)))
	}
	for i := 0; i < 150; i++ {
		if Healthy() {
			return os.WriteFile(filepath.Join(dir, "keys.sha"), []byte(sum), 0o600)
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("model proxy not answering on 127.0.0.1:%d after 5 minutes; check: %s -p %s logs models", Port, strings.Join(c, " "), Project)
}

// API calls the proxy with the given key ("" = master key).
func API(key, method, path string, body any) ([]byte, error) {
	if key == "" {
		k, err := MasterKey()
		if err != nil {
			return nil, err
		}
		key = k
	}
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, URL()+path, r)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	c := http.Client{Timeout: 30 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("model proxy: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("model proxy: %s %s: %s", method, path, resp.Status)
	}
	return b, nil
}

// KeyRequest is the body that mints a sandbox's key: its models only, no
// MCP server, owned by the proxy's admin (who connected the providers).
func KeyRequest(alias string, models []string, entry string, tools []string) map[string]any {
	perm := map[string]any{"mcp_servers": []string{"no-mcp-servers"}}
	if entry != "" && len(tools) > 0 {
		perm = map[string]any{"mcp_servers": []string{entry}, "mcp_tool_permissions": map[string]any{entry: tools}}
	}
	return map[string]any{
		"key_alias":         alias,
		"user_id":           User,
		"models":            models,
		"duration":          "7d",
		"object_permission": perm,
	}
}

// Model is one model a key sees at the proxy, with the token limits the
// proxy reports for it (0 when it reports none).
type Model struct {
	ID      string
	In, Out int
}

// KeyLeft says how long the key with this alias is still valid at the proxy
// and a sum of what it allows. No such key: zero time.
func KeyLeft(alias string) (time.Duration, string, error) {
	b, err := API("", "GET", "/key/list?return_full_object=true&key_alias="+url.QueryEscape(alias), nil)
	if err != nil {
		return 0, "", err
	}
	left, allows := keyState(b)
	return left, allows, nil
}

// keyState reads the answer of /key/list: the time left and what the one
// key allows. Zero time: no single usable key, or a key that is not as zero
// makes it (another owner, a team, or a permission zero never asks for).
func keyState(b []byte) (time.Duration, string) {
	var v struct {
		Keys []struct {
			Expires time.Time                  `json:"expires"`
			Blocked bool                       `json:"blocked"`
			Models  []string                   `json:"models"`
			User    string                     `json:"user_id"`
			Team    *string                    `json:"team_id"`
			Routes  []string                   `json:"allowed_routes"`
			Perm    map[string]json.RawMessage `json:"object_permission"`
		} `json:"keys"`
	}
	if json.Unmarshal(b, &v) != nil || len(v.Keys) != 1 {
		return 0, ""
	}
	k := v.Keys[0]
	if k.Blocked || k.User != User || k.Team != nil || len(k.Routes) > 0 || k.Expires.IsZero() {
		return 0, ""
	}
	var servers []string
	var tools map[string][]string
	for name, raw := range k.Perm {
		switch name {
		case "object_permission_id":
		case "mcp_servers":
			if json.Unmarshal(raw, &servers) != nil {
				return 0, ""
			}
		case "mcp_tool_permissions":
			if json.Unmarshal(raw, &tools) != nil {
				return 0, ""
			}
		default:
			if t := strings.TrimSpace(string(raw)); t != "null" && t != "[]" && t != "{}" && t != "false" {
				return 0, ""
			}
		}
	}
	return time.Until(k.Expires), allowSum(k.Models, servers, tools)
}

// allowSum is one text for what a key allows, the same for every order.
func allowSum(models, servers []string, tools map[string][]string) string {
	models, servers = slices.Clone(models), slices.Clone(servers)
	slices.Sort(models)
	slices.Sort(servers)
	perm := map[string][]string{}
	for e, t := range tools {
		t = slices.Clone(t)
		slices.Sort(t)
		perm[e] = t
	}
	b, _ := json.Marshal([]any{append([]string{}, models...), append([]string{}, servers...), perm})
	return string(b)
}

// KeyAllows is the sum KeyLeft gives for a key made from this request.
func KeyAllows(models []string, entry string, tools []string) string {
	if entry != "" && len(tools) > 0 {
		return allowSum(models, []string{entry}, map[string][]string{entry: tools})
	}
	return allowSum(models, []string{"no-mcp-servers"}, nil)
}

// Models reads the model list a key sees. Wildcard entries are dropped,
// and so is every model the proxy marks with a mode opencode cannot chat with
// (embedding, image_generation, ...). A model without a mode is kept.
func Models(list []byte) ([]Model, error) {
	var v struct {
		Data []struct {
			ID   string `json:"id"`
			Mode string `json:"mode"`
			In   int    `json:"max_input_tokens"`
			Out  int    `json:"max_output_tokens"`
		} `json:"data"`
	}
	if err := json.Unmarshal(list, &v); err != nil {
		return nil, fmt.Errorf("model list not readable")
	}
	var ms []Model
	for _, d := range v.Data {
		if d.ID == "" || strings.Contains(d.ID, "*") {
			continue
		}
		if d.Mode != "" && d.Mode != "chat" && d.Mode != "responses" {
			continue
		}
		ms = append(ms, Model{d.ID, d.In, d.Out})
	}
	sort.Slice(ms, func(i, j int) bool { return ms[i].ID < ms[j].ID })
	return ms, nil
}

// OpencodeProvider is the opencode provider entry for the proxy. opencode finds
// no model of the proxy by itself (PoC 21), so every model is written, with
// the proxy's limits where it reports them.
func OpencodeProvider(ms []core.Model) map[string]any {
	models := map[string]any{}
	for _, pm := range ms {
		m := map[string]any{"name": pm.ID}
		if pm.Context > 0 && pm.Output > 0 {
			m["limit"] = map[string]any{"context": pm.Context, "output": pm.Output}
		}
		if strings.Contains(pm.ID, "claude") {
			m["compatibility"] = map[string]any{"cacheFormat": "anthropic"}
		}
		models[pm.ID] = m
	}
	return map[string]any{
		"name":    "LLM",
		"env":     []string{KeyEnv},
		"package": "@opencode/ai/providers/openai-compatible",
		"settings": map[string]any{
			"baseURL": fmt.Sprintf("http://%s:%d/v1", core.SandboxHost, Port),
			"apiKey":  "{env:" + KeyEnv + "}",
		},
		"models": models,
	}
}

// Policy lets the sandbox's model clients reach the proxy and binds the
// sandbox's key to it: the sandbox holds a placeholder, the real key is put
// in on the way to the proxy and nowhere else (PoC 20).
func Policy(provider string, binaries []string) map[string]any {
	var rules []map[string]any
	for _, r := range Routes {
		rules = append(rules, map[string]any{"allow": r.Matcher()})
	}
	var bins []map[string]any
	for _, b := range binaries {
		bins = append(bins, map[string]any{"path": b})
	}
	return map[string]any{
		"name": Rule,
		"endpoints": []map[string]any{{
			"host": core.SandboxHost, "port": Port, "protocol": "rest", "enforcement": "enforce",
			"credential_binding": map[string]any{"provider": provider},
			"rules":              rules,
		}},
		"binaries": bins,
	}
}

// Routes is all of the proxy a sandbox may call: the model list and the
// calls that ask a model. The key is one of the proxy's admin user, so every
// other path (keys, users, credentials, MCP servers) is closed here, outside
// the sandbox.
var Routes = []core.EgressRule{
	{Method: "GET", Path: "/v1/models"},
	{Method: "POST", Path: "/v1/chat/completions"},
	{Method: "POST", Path: "/v1/responses"},
	{Method: "POST", Path: "/v1/messages"},
	{Method: "POST", Path: "/v1/messages/count_tokens"},
	{Method: "POST", Path: "/v1/embeddings"},
	{Method: "POST", Path: "/mcp"},
}

// Login is the doctor check of a setup with the model proxy: the
// provider logins live in the proxy, not in the host's opencode.
func Login() string {
	ui := fmt.Sprintf("http://127.0.0.1:%d/ui/", Port)
	b, err := API("", "GET", "/credentials/user_connections", nil)
	if err != nil {
		return "the model proxy does not answer; zero up in a workspace with models starts it"
	}
	if n := NotConnected(b); len(n) > 0 {
		return strings.Join(n, ", ") + " not connected; connect it in the proxy's UI: " + ui + " (Models + Endpoints, LLM Credentials, Connect)"
	}
	return ""
}

func Conns() []byte {
	b, _ := API("", "GET", "/credentials/user_connections", nil)
	return b
}

// NotConnected names the provider logins the proxy's user has not made yet.
func NotConnected(list []byte) []string {
	var v struct {
		Connections []struct {
			Name      string `json:"credential_name"`
			Connected bool   `json:"connected"`
		} `json:"connections"`
	}
	json.Unmarshal(list, &v)
	var out []string
	for _, c := range v.Connections {
		if !c.Connected {
			out = append(out, c.Name)
		}
	}
	return out
}

// ProviderKeys runs each provider's key command (no shell) and takes the
// first line it prints. The key goes to the proxy through the environment of
// the compose command only; zero writes it to no file (ADR 0056).
// KeyTimeout bounds a key command; it runs under the lock of the parts.
const KeyTimeout = 30 * time.Second

// proxyImage is one image of the parts with its unpacked size for linux/amd64,
// measured by pulling each digest into a throwaway podman store and reading
// the image size (#445). The LiteLLM image has 24 compressed layers of about
// 0.41 GiB in total; the 2.4 GB in the issue was the whole VM root disk, not
// the image. arm64 was checked only by its compressed size (about the same).
type proxyImage struct {
	Ref   string
	Bytes uint64
}

// proxyImages must name the images of compose.yaml (a test checks it).
var proxyImages = []proxyImage{
	{"docker.io/library/postgres@sha256:f9cf3e1f0066f0eb0c48707d864f0ac5941e9ff454a072077d97a4d278d07d73", 300391024},
	{"ghcr.io/berriai/litellm@sha256:1050d2c9ca58399de9cd51df6eb503812af697717f54d2f08c1c30589c75e1f7", 1388033968},
}

// FreeSpace returns the bytes available to unprivileged users on the file
// system of path.
func FreeSpace(path string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil
}

// imageRuntime runs the runtime's own image commands for compose command c:
// podman through its API socket, docker through its CLI.
func imageRuntime(c []string, args ...string) (string, error) {
	if podmanParts(c) {
		return podmanRemote(args...)
	}
	return core.Sh("docker", args...)
}

// missingImages returns the proxy images the runtime does not hold yet.
func missingImages(c []string) []proxyImage {
	var miss []proxyImage
	for _, im := range proxyImages {
		if _, err := imageRuntime(c, "image", "inspect", im.Ref); err != nil {
			miss = append(miss, im)
		}
	}
	return miss
}

// checkFreeSpace says up front how much free space the missing proxy images
// need on the disk where the runtime keeps its images, and refuses before the
// pull when the disk has less (#445). Images already present need nothing.
// A runtime or disk that cannot be asked is not a reason to stop: compose
// decides.
func checkFreeSpace(out io.Writer, c []string) error {
	miss := missingImages(c)
	if len(miss) == 0 {
		return nil
	}
	var need uint64
	for _, im := range miss {
		need += im.Bytes
	}
	name := c[0]
	var root string
	if podmanParts(c) {
		root, _ = podmanRemote("info", "--format", "{{.Store.GraphRoot}}")
	} else {
		root, _ = core.Sh("docker", "info", "--format", "{{.DockerRootDir}}")
	}
	if root == "" {
		return nil
	}
	free, err := FreeSpace(root)
	if err != nil {
		return nil
	}
	fmt.Fprintf(out, "model proxy: %s needs about %.1f GB free for %d image(s) on %s, %.1f GB free now\n", name, float64(need)/1e9, len(miss), root, float64(free)/1e9)
	if free < need {
		return fmt.Errorf("model proxy: not enough free space for %s images on %s (%.1f GB free, about %.1f GB needed); free space, then zero up", name, root, float64(free)/1e9, float64(need)/1e9)
	}
	return nil
}

// ComposeTimeout bounds one compose run of the parts (a pull, the start of
// the services). Podman's compose can wait forever on a health check.
const ComposeTimeout = 10 * time.Minute

func ProviderKeys(cmds map[string]string) (map[string]string, error) {
	keys := map[string]string{}
	for p, c := range cmds {
		f := strings.Fields(c)
		if len(f) == 0 {
			return nil, fmt.Errorf("provider_keys.%s: no command", p)
		}
		ctx, cancel := context.WithTimeout(context.Background(), KeyTimeout)
		out, err := exec.CommandContext(ctx, f[0], f[1:]...).Output()
		cancel()
		line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
		if line = strings.TrimSpace(line); err != nil || line == "" {
			// Neither the command nor what it printed: both can hold the key.
			return nil, fmt.Errorf("provider_keys.%s: its command gave no key within %s; run it by hand to see why", p, KeyTimeout)
		}
		keys[p] = line
	}
	return keys, nil
}

// KeysSum lets zero see that a key changed without keeping the key.
func KeysSum(keys map[string]string) string {
	names := make([]string, 0, len(keys))
	for p := range keys {
		names = append(names, p)
	}
	slices.Sort(names)
	h := sha256.New()
	for _, p := range names {
		fmt.Fprintf(h, "%s=%s\n", p, keys[p])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ProviderKeysProblem is the doctor check: every key command prints a key.
func ProviderKeysProblem(cmds map[string]string) string {
	if _, err := ProviderKeys(cmds); err != nil {
		return err.Error()
	}
	return ""
}

// EndpointModels is an endpoint with the models it listed at proxy start.
type EndpointModels struct {
	core.Endpoint
	IDs []string
}

// ApprovedEndpoints returns the endpoints of eps that the user approved: one
// approved entry with the same name, base_url and allow_http. An endpoint
// that is new, or whose base_url changed since the approval, is refused with
// its name and no key: the key goes to base_url, so a team change of it is a
// question (ADR 0096). Removing an endpoint needs nothing.
func ApprovedEndpoints(eps, approved []core.Endpoint) ([]core.Endpoint, error) {
	var ok []core.Endpoint
	var refused []string
	for _, e := range eps {
		found := false
		for _, a := range approved {
			if a == e {
				found = true
				break
			}
		}
		if found {
			ok = append(ok, e)
		} else {
			refused = append(refused, e.Name+" "+e.BaseURL)
		}
	}
	if len(refused) > 0 {
		return ok, fmt.Errorf("endpoints not approved: %s; their key would go to that address: zero config edit, or zero up to answer the question", strings.Join(refused, ", "))
	}
	return ok, nil
}

// EndpointEnv is the variable that holds the endpoint's key in the proxy.
func EndpointEnv(name string) string { return "ZERO_ENDPOINT_" + strings.ToUpper(name) + "_KEY" }

// ComposeFor is the Compose file with the key variable of every endpoint;
// the value comes from the compose command's environment, as for providers.
func ComposeFor(eps []core.Endpoint) []byte {
	const anchor = "      OPENROUTER_API_KEY: ${ZERO_KEY_OPENROUTER-}\n"
	add := ""
	for _, e := range eps {
		add += fmt.Sprintf("      %s: ${ZERO_KEY_%s-}\n", EndpointEnv(e.Name), strings.ToUpper(e.Name))
	}
	out := strings.Replace(string(ComposeYAML), anchor, anchor+add, 1)
	// An own endpoint may sit behind a private CA (the host trusts it, the
	// container does not). The host's CA bundle is mounted read-only and
	// named to LiteLLM; without endpoints the compose file is unchanged.
	if len(eps) > 0 {
		const vol = "      - ./litellm.yaml:/app/config.yaml:ro\n"
		out = strings.Replace(out, vol, vol+"      - "+CABundle+":/etc/zero/ca-bundle.crt:ro\n", 1)
		out = strings.Replace(out, anchor, anchor+"      SSL_CERT_FILE: /etc/zero/ca-bundle.crt\n      REQUESTS_CA_BUNDLE: /etc/zero/ca-bundle.crt\n", 1)
	}
	return []byte(out)
}

// CABundle is the host's system CA bundle (the store zero's own requests
// use). Debian and Ubuntu keep the merged bundle here.
const CABundle = "/etc/ssl/certs/ca-certificates.crt"

// EndpointIDs lists the models of the endpoint with its key (ADR 0072).
// Neither the key nor the answer goes into an error.
func EndpointIDs(e core.Endpoint, key string) ([]string, error) {
	if p := e.Problem(); p != "" {
		return nil, errors.New(p)
	}
	return fetchIDs(e, key)
}

func fetchIDs(e core.Endpoint, key string) ([]string, error) {
	req, err := http.NewRequest("GET", strings.TrimRight(e.BaseURL, "/")+"/v1/models", nil)
	if err != nil {
		return nil, fmt.Errorf("endpoints.%s: %v", e.Name, err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	c := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("endpoints.%s: %s/v1/models does not answer: %v", e.Name, e.BaseURL, errors.Unwrap(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("endpoints.%s: %s/v1/models: %s (is provider_keys.%s a key of it?)", e.Name, e.BaseURL, resp.Status, e.Name)
	}
	var v struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&v); err != nil {
		return nil, fmt.Errorf("endpoints.%s: %s/v1/models: not a model list", e.Name, e.BaseURL)
	}
	var ids []string
	for _, d := range v.Data {
		if core.ModelNameRe.MatchString(d.ID) && !slices.Contains(ids, d.ID) {
			ids = append(ids, d.ID)
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("endpoints.%s: %s/v1/models lists no usable model", e.Name, e.BaseURL)
	}
	sort.Strings(ids)
	return ids, nil
}

// EndpointsProblem is the doctor check: every endpoint lists models with its key.
func EndpointsProblem(eps []core.Endpoint, cmds map[string]string) string {
	if len(eps) == 0 {
		return ""
	}
	// The key goes to base_url: refused before any key command runs or any
	// request is made (doctor is not an exception; ADR 0096).
	if err := checkEndpointApproval(eps); err != nil {
		return err.Error()
	}
	keys, err := ProviderKeys(cmds)
	if err != nil {
		return err.Error()
	}
	for _, e := range eps {
		if _, err := EndpointIDs(e, keys[e.Name]); err != nil {
			return err.Error()
		}
	}
	return ""
}
