# MCP access: GitLab and Kubernetes, read-only, three paths

Status: design for ADR 0098 (proposed). Read it first for the decision; this page shows what a user writes.

Labels used on this page:

- **REAL** — output from a command that was run; the section states the run date (2026-12-29 for sections 1, 2, 6; 2026-12-30 for the `mcp_tokens` block in section 3). Values are trimmed; placeholders replace hosts and names.
- **MOCK-UP** — a config the user would write. Not run. Each becomes REAL when its PoC passes (see section 6).

Placeholders: `<gitlab host>`, `<kube context>`, `<workspace>`. The LiteLLM host is `litellm.localhost` (path 1).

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

## 2. Path 1: LiteLLM (`https://litellm.localhost`), an upstream behind zero's front door

Status today (REAL, `GET /v1/mcp/server` with the master key, credential fields not printed):

```
$ curl https://litellm.localhost/v1/mcp/server -H "Authorization: Bearer $LITELLM_MASTER_KEY"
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

MOCK-UP key (zero holds this per-workspace LiteLLM key; the sandbox never gets it. zero sends the grant through `/key/update`; the key value is the one zero minted with `/key/generate`, not the sandbox's bearer):

```bash
curl -X POST https://litellm.localhost/key/update \
  -H "Authorization: Bearer $LITELLM_MASTER_KEY" -H "Content-Type: application/json" \
  -d '{"key": "<zero workspace key>", "object_permission": {"mcp_servers": ["gitlab_readonly"]}}'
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

### Personal token command (`mcp_tokens`, #442, ADR 0099)

The relay can take a server's token from a command you own, not from an environment variable. The command runs on this machine at each request, so a rotated token needs no restart. The token binds by server name: `mcp_tokens.<name>` is used for the `mcp_servers` entry with `name: <name>`.

Copy-paste setup (run as your login user):

```bash
# 1. Store the command in your own file. It never goes to the team config.
zero config set --global mcp_tokens.gitlab-ro 'glab config get token --host <gitlab host>'

# 2. Check that zero sees it. The command is never printed.
zero config list --global                        # prints: mcp_tokens.gitlab-ro set
zero config get --global mcp_tokens.gitlab-ro    # refused: zero does not print it

# 3. Grant the server in the workspace policy (the name must match step 1).
#    Under workspaces.<name>.policy in ~/.config/zero/config.yaml (see policy.md, "MCP servers"):
#      workspaces:
#        app:
#          directories: [...]
#          policy:
#            mcp_servers:
#              - name: gitlab-ro
#                url: https://<gitlab host>/api/v4/mcp
#                token_env: GITLAB_RO_TOKEN   # still required by validation; unused when the command is set
#                tools: [get_project]
```

`token_env` is still required: `zero config list` refuses a server without it, even when `mcp_tokens.<name>` is set. It names a variable (for example `GITLAB_RO_TOKEN`) and does not need to be set on the host. It is read only as the fallback when no command is set.

Real output (REAL, run 2026-12-30 with an isolated HOME and XDG_RUNTIME_DIR, `echo` as a stand-in command, path and host trimmed):

```
$ zero config set --global mcp_tokens.gitlab-ro 'echo tok123'
changed mcp_tokens.gitlab-ro (personal, <home>/.local/state/zero/local.yaml; never in the team config)
$ zero config list --global
mcp_tokens.gitlab-ro set
$ zero config get --global mcp_tokens.gitlab-ro
zero: mcp_tokens.gitlab-ro holds a command that runs on this machine; zero does not print it. Set it with zero config set --global mcp_tokens.gitlab-ro COMMAND
Exit code: 2
```

What to expect:

- The command has no shell: no pipes and no `$VAR` expansion. Write a plain command, or a script path. (Code: `mcpToken` splits the command with `strings.Fields` and runs it with `exec`; not run as a live check.)
- A command that fails or prints nothing grants nothing. The relay answers HTTP 403 with the text `zero: mcp server <name> has no token on the host: mcp_tokens.<name>: its command gave no token; run it by hand to see why` (Code: `mcprelay`/`mcpToken`; the 403 text is not run live).
- A `mcp_tokens` block in the team config (`config.yaml`) is refused at load. The refusal names both files and says to move the block into `local.yaml` by hand (REAL, run 2026-12-30: `zero config list --global` and `zero doctor` both print it).
- With no command set, the relay uses `token_env` (the environment variable), as before.

Checked by unit tests (`go test -run 'TestRelayToken|TestMCPToken' ./internal/zero/`, PASS 2026-12-30): command wins, env fallback, fail closed, personal key only. A granted MCP call through a running sandbox was not run.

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
| Path 2 (zero local, the sandbox front door) | NOT BUILT |
| Path 3 (agentgateway in the cluster) | NOT RUN (no agentgateway deployed) |
| Warden for GitLab/Kubernetes | NOT RUN (PoC 16 covers policy only) |

## 7. Threat notes

Rows in `docs/attack-paths.md`: P47–P56. Mapping of the threats below to those rows:

| Threat | Row | Mitigation in this design |
|---|---|---|
| T1 Sandbox calls an MCP server or upstream directly | P47 | Servers bind to loopback or the cluster network; the sandbox reaches only zero's front door (ADR 0049 point 5 egress rule; ADR 0082 `policy.network.allow` must not list the MCP host: unproven, PoC D) |
| T2 Upstream token leaks into the sandbox through a config or an error | P48 | Token only in the host's env or file; the sandbox gets a server name and URL |
| T3 Write through a read tool | P49 | Upstream permissions are the control: GitLab fine-grained PAT with read permissions only (the `mcp` OAuth scope is not checked per action); `read_only` / `X-Gitlab-Mcp-Server-Read-Only` are a second layer |
| T4 Kubernetes Secret read via `resources_get` | P50 | `view` has no Secret rule (REAL, dev cluster); `denied_resources` Secret entry as second layer |
| T5 A tool list widened by a repo, role or upstream default | P51 | Only the workspace policy names servers (ADR 0087 rules 3, 5); `allow_all_keys: false` on the new LiteLLM servers (the `artifacts` server has `true`, REAL) |
| T6 Hostile tool output (prompt injection in an issue or a pod log) | P52 | Accepted: output is untrusted context (P46 class). Mitigation is read-only permissions, not filtering |
| T7 GitLab token has more permissions than the tools need | P49, P54 | One token per workspace, read permissions only; revoked on `zero rm` (to build) |
| T8 Long-lived Kubernetes token | P53 | `kubectl create token --duration` (bounded); rotated at `zero up` (to build) |
| T9 LiteLLM master key or host admin key reaches a sandbox | P56 | Sandbox gets its own key only; ADR 0049 amendment (2026-11-27): admin API refused in a run (403). Keys of admin users remain a risk |

## 8. Recommendation

**One front door for sandboxes: zero's host-side proxy.** A sandbox reaches the proxy at `host.openshell.internal` on a fixed port (`127.0.0.1` inside a sandbox is the sandbox itself). It gets one server name and URL per granted server. Upstream ports (kube 18093, LiteLLM, agentgateway 18091) must not be reachable from a sandbox: **unproven**, PoC D tests it. zero forwards each server to its upstream: direct (host token), LiteLLM (`litellm.localhost`, ADR 0055, in code today), or agentgateway (opt-in after its PoC). Users outside a sandbox may also use `litellm.localhost` or the agentgateway URL directly with the same server definitions.

Warden: evaluate for the `direct` token broker after a GitLab and Kubernetes provider PoC. Do not switch Phase 1 to it.

## 9. Step list (small PRs, PoC before code)

Each step is one PR. A step's zero code starts only after its PoC prints PASS.

1. **ADR 0098 accepted** (this PR's decision) and threat rows P47–P56 in `docs/attack-paths.md`. Docs only.
2. **PoC A (Kubernetes read-only):** kubernetes-mcp-server with `read_only = true`, `denied_resources` for Secret, and a ServiceAccount bound to `view`. Prints PASS when a `secrets` read is refused and a pod read works. Output to `pocs/`.
3. **PoC B (GitLab read-only):** GitLab MCP with a fresh fine-grained PAT (MCP tool Execute + read permissions). Prints PASS when a read tool works and a write tool is refused. Needs a fresh token (the stored one is revoked).
4. **PoC C (LiteLLM path):** GitLab and kube servers behind `litellm.localhost` with `allow_all_keys: false` and per-key `object_permission.mcp_servers`. Prints PASS for a granted key and a refused key. Runs on the team LiteLLM (v1.115.0) or a local one.
5. **PoC D (front door):** from inside a sandbox, PASS needs all of: (a) the proxy address `host.openshell.internal:<port>` answers with the workspace's bearer key; (b) it forwards only granted servers; (c) a direct connection from the sandbox to the kube server (18093), LiteLLM and agentgateway (18091) is refused or times out; (d) `127.0.0.1` in the sandbox does not reach any of them; (e) a request with no or another workspace's key is refused. Prints PASS for each check. Identity question (ADR 0098 Finding 7) is answered here.
6. **zero code, small PRs:** (a) `mcp:` block in workspace policy (name, URL, `token_env`, tool list), `zero config check` fails on a clash (P43); (b) the front-door listener and `via: direct`; (c) `via: litellm`, reusing `mcpProvider`; (d) kube server start/stop with the workspace (ToolProvider, ADR 0084).
7. **agentgateway (`via: agentgateway`)**, opt-in, after PoC 15 or 37 passes against the front door and SPIRE or the tool key is decided (ADR 0090, 0093).
8. **Warden comparison PoC** for GitLab and Kubernetes (separate issue; ADR before any switch).
