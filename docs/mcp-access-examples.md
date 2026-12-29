# MCP access: GitLab and Kubernetes, read-only, three paths

Status: design for ADR 0098 (proposed). Read it first for the decision; this page shows what a user writes.

Labels used on this page:

- **REAL** — output from a command run on 2026-12-29 (kubernetes-mcp-server v0.2.0 on a laptop, read-only cluster checks on a dev cluster, the dev cluster's LiteLLM API). Values are trimmed; placeholders replace hosts and names.
- **MOCK-UP** — a config the user would write. Not run. Each becomes REAL when its PoC passes (see the last section).

Placeholders: `<litellm host>`, `<gitlab host>`, `<kube context>`, `<workspace>`.

## 1. Prove the Kubernetes server is read-only (REAL)

The read-only config is one TOML file. This is the MOCK-UP the user writes:

```toml
# MOCK-UP: kubernetes-mcp-server, read-only, Secrets denied
port = "18093"
bind_address = "127.0.0.1"
read_only = true
disable_destructive = true

[[denied_resources]]
group = ""
version = "v1"
kind = "Secret"
```

Run with the same config, the server answers (REAL, no cluster reached, `kubeconfig` pointed at a dummy file; the JSON-RPC call sequence was initialize, initialized, tools/list; output trimmed):

```
$ kmcp --version
v0.2.0
$ curl -X POST http://127.0.0.1:18093/mcp ... method=tools/list   # after initialize
14 tool names:
api_resources_list events_list namespaces_list nodes_log nodes_stats_summary nodes_top
pods_get pods_list pods_list_in_namespace pods_log pods_top projects_list resources_get resources_list
```

`read_only` hides the write tools. It does not stop reads: `resources_get` can still read any object the identity can get (docs: "including Secrets"). The control is the identity, below.

The identity: the built-in ClusterRole `view` was read from the dev cluster (REAL, read-only `get clusterrole view`).

The built-in `view` ClusterRole was checked on the dev cluster: it has **no Secret rule** (`no secrets rule in view`). So a ServiceAccount bound to `view` cannot read Secrets, and the `denied_resources` line is a second layer, not the only one.

## 2. Path 1: LiteLLM (`https://<litellm host>`)

Status today (REAL, `GET /v1/mcp/server` with the master key, credential fields not printed):

```
$ curl https://<litellm host>/v1/mcp/server -H "Authorization: Bearer $LITELLM_MASTER_KEY"
servers: 1   is_config: false   transport: http   auth_type: none   allow_all_keys: true
```

The dev cluster's LiteLLM has one MCP server, and it is not GitLab or Kubernetes. Adding them is the first build step.

MOCK-UP config (LiteLLM `config.yaml`, zero writes it from the workspace policy):

```yaml
mcp_servers:
  gitlab_readonly:
    url: "https://<gitlab host>/api/v4/mcp"
    transport: "http"
    auth_type: "bearer_token"
    auth_value: os.environ/GITLAB_MCP_TOKEN   # in the proxy's env, never in this file
  kube_readonly:
    url: "http://kube-mcp.<namespace>.svc:18093/mcp"
    transport: "http"
    # no auth: the kube MCP server holds its own ServiceAccount token
```

MOCK-UP key (what a sandbox's proxy key gets, per role; zero sends this through `/key/update`):

```bash
curl -X POST https://<litellm host>/key/update \
  -H "Authorization: Bearer $LITELLM_MASTER_KEY" -H "Content-Type: application/json" \
  -d '{"key": "<sandbox key>", "object_permission": {"mcp_servers": ["gitlab_readonly"]}}'
```

Known from PoC 27 (PoC 27 run on LiteLLM v1.110.3; the cluster runs v1.115.0, not yet re-run there): a key with a list sees only those tools; `no-mcp-servers` sees none; a changed list holds at the next request. Stdio is off by default (`LITELLM_ENABLE_MCP_STDIO`); this design uses HTTP only.

## 3. Path 2: locally through zero (MOCK-UP)

The user lists the servers in the workspace policy. A name only, never a token value (ADR 0087 rule 4):

```yaml
# MOCK-UP: workspace policy, `zero` config
mcp:
  gitlab_readonly:
    url: https://<gitlab host>/api/v4/mcp
    token_env: ZERO_GITLAB_MCP_TOKEN   # the host's env var name, value never in this file
  kube_readonly:
    url: http://127.0.0.1:18093/mcp     # kubernetes-mcp-server, started by zero on the host
roles:
  reviewer:
    mcp: [gitlab_readonly, kube_readonly]
```

What the user sees (MOCK-UP status, not yet built):

```
$ zero -w <workspace> status
mcp: gitlab_readonly (token from env, granted)  kube_readonly (granted, read-only)
```

Grant and revoke follow the workspace (`zero up`, `zero pause`, `zero rm`), like the other tool providers (ADR 0084).

## 4. Path 3: through agentgateway (MOCK-UP)

agentgateway verifies the sandbox's identity and holds the backend token. The config is PoC 15's shape with the two servers as targets. MOCK-UP:

```yaml
# MOCK-UP: agentgateway, two MCP targets, identity from SPIRE (ADR 0093)
mcp:
  port: 18091
  policies:
    jwtAuth: {mode: strict, issuer: <issuer>, audiences: [zero-mcp], jwks: {file: /w/jwks.json}}
    extAuthz:                       # zero-cp answers per request: token + tool list
      host: 127.0.0.1:18090
      protocol: {http: {path: '"/authz/"', addRequestHeaders: {x-zero-subject: jwt.sub}}}
  targets:
  - name: gitlab
    mcp: {host: https://<gitlab host>/api/v4/mcp}
  - name: kube
    mcp: {host: http://127.0.0.1:18093/mcp}
```

Proven earlier (PoC 14 and 15, REAL then, in their own READMEs): one identity gets only its tool list; a tool outside the list is refused; a removed session fails closed. Not in the cluster: agentgateway is not deployed there.

## 5. What the user does not do

- No token in a sandbox, a repo, or a `config` file: `token_env` names a variable; LiteLLM reads `os.environ/...`.
- No `write` tools. The GitLab token has read scopes only; Kubernetes uses `view` minus Secrets.

## 6. Live status (what is run, what is not)

| Check | Status |
|---|---|
| kubernetes-mcp-server v0.2.0 starts read-only, lists 14 read tools | REAL (2026-12-29) |
| `view` ClusterRole has no Secret rule (dev cluster) | REAL (2026-12-29) |
| LiteLLM API answers, 1 MCP server, not ours | REAL (2026-12-29) |
| GitLab MCP endpoint answers 401 without a token | REAL (2026-12-29) |
| GitLab MCP with the stored admin token | **blocked: token revoked** (`invalid_token`, 2026-12-29); not used further |
| Path 1 (LiteLLM with GitLab and kube servers) | NOT RUN |
| Path 2 (zero local) | NOT BUILT |
| Path 3 (agentgateway in the cluster) | NOT RUN (no agentgateway deployed) |
| Warden for GitLab/Kubernetes | NOT RUN (PoC 16 covers policy only) |

## 7. Threat notes

Rows added to `docs/attack-paths.md` as P47–P55 in this PR (threat T1–T9 below map to them in order: T1 P47, T2 P48, T3 P49, T4 P50, T5 P51 (see note), T6 P52, T7 P49/P54, T8 P53, T9 P55):

| Threat | Mitigation in this design |
|---|---|
| T1 Sandbox calls the MCP server directly (token in a URL, port open) | Servers bind to loopback or the cluster network; no sandbox egress to them (ADR 0084 rule 2) |
| T2 Token leaks into the sandbox through a config or an error | Token only in the MCP host's env or file; the sandbox gets a name or a placeholder |
| T3 Write through a read tool | Credential scope + RBAC are the control; `read_only` is a second layer, not the first |
| T4 Kubernetes Secret read via `resources_get` | `view` has no Secret rule; `denied_resources` Secret entry |
| T5 A tool list widened by a repo or a role (LiteLLM key sees tools outside its grant: P51) | Only the workspace policy names servers (ADR 0087 rule 3, 5); set `allow_all_keys: false` on the new servers |
| T6 Hostile tool output (prompt injection in an issue or a pod log) | Accepted: output is untrusted context (P46). Mitigation is read-only scope, not filtering |
| T7 GitLab token has more scopes than the tools need | One token per workspace, read scopes only, revoked on `zero rm` |
| T8 Long-lived Kubernetes token | `kubectl create token --duration` (bounded); rotated at `zero up` |
| T9 LiteLLM master key reaches a sandbox | Sandbox gets its own key only (PoC 17/18: no admin API access) |

## 8. Recommendation

**Default: path 2 (zero local) for a single user, path 1 (LiteLLM) when the dev cluster's LiteLLM is the front door.** Path 3 only with SPIRE. The shared piece is the same server definition and read-only identity in all three.

Warden: evaluate for the GitLab token broker (PoC 16 proved policy and audit; GitLab and Kubernetes providers not proven). Do not switch Phase 1 to it.

## 9. Step list (small PRs)

1. ADR 0098 accepted (this PR is the draft). Attack rows T1–T9 in `docs/attack-paths.md`.
2. PoC 40-series: kubernetes-mcp-server behind LiteLLM on the dev cluster, with a `view`-minus-Secret ServiceAccount. Output into `pocs/`.
3. PoC: GitLab MCP behind LiteLLM with a read-only fine-grained token (needs a fresh token; the stored one is revoked).
4. zero: the `mcp:` block in workspace policy (name, URL, `token_env`), `zero config check` fails on a clash (P43).
5. zero: path 2 host-side proxy and kube server start/stop with the workspace (ToolProvider, ADR 0084).
6. agentgateway path (path 3) as an opt-in, after SPIRE grants per-workspace identity (ADR 0093).
7. Warden comparison PoC for GitLab and Kubernetes (separate issue; ADR before any switch).
