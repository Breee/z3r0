---
status: accepted
date: 2026-12-29
deciders: bree
requirements: [Z-INV-1, Z-INV-4, Z-INV-6]
---

# 0098. GitLab and Kubernetes MCP, read-only, on three paths

Refers to #297, #379, #178, #133, #419, ADR 0043, 0049, 0055, 0082, 0084, 0087, 0090, 0093.

> Amended by ADR 0104 (decision 7): the Kubernetes and GitLab paths are one grant per service (`Grant(ws, scope)`), and the GitLab tool path through the model proxy (ADR 0055) is removed. Kubernetes identity is a ServiceAccount by default.

> Amended (ADR 0104, #491, #492): the relay takes a workspace's forge token from zero's host state. `mcpToken` has one more source, and it is the only source for the server named `forge`: the token zero minted for the workspace's forge tools, read from the sandbox's state dir in one record, `relay.json` (mode 0600, never in the sandbox, written whole by temp file and rename). The record holds the token with its ID, label, tools and URL. The server fails closed without it; `token_env` and `mcp_tokens` are never read for `forge`. The other servers keep their sources: `mcp_tokens.<name>` (ADR 0099), then `token_env`. The name `forge` is reserved: `core.CheckMCPServers` refuses it in every config (user, team, repo), and `loadPolicy` refuses a duplicate. No second config surface: zero adds the `forge` server to the workspace policy from the workspace's tools, so approval shows it as a widening. zero mints the token at `zero create` and `zero up` (renewed when less than 12 hours are left or the tools or URL changed). upkeep in `zero-cp` renews it while the sandbox runs, from the tools in its record. `zero pause` and `zero rm` revoke it; the orphan sweep and `zero ps` count the record too. The model-proxy tool token (ADR 0055) is separate and goes with the LiteLLM path.

## Context and Problem Statement

The first step is two MCP servers, read-only: GitLab and Kubernetes. The user wants them three ways: through the team LiteLLM (`litellm.localhost`), locally through zero, and through agentgateway. The sandbox is untrusted. No long-lived credential may sit in it. MCP servers never run in the sandbox (#379).

What exists:

- zero has the seam: `core.ToolProvider` (`internal/core/interfaces.go`, ADR 0084). `mcpProvider` (`internal/zero/mcpproxy.go`) already gives a workspace an entry in the LiteLLM MCP gateway (ADR 0055, PoC 27). That is code, not a PoC.
- agentgateway: PoC 15 (GitLab, SPIRE) and PoC 37 (GitLab, tool key, 35/35 PASS, agentgateway 1.7.0). Not in zero's code. Not deployed in the cluster.
- kubernetes-mcp-server behind agentgateway: PoC 14 (25/25). Not in zero's code.
- Warden (PoC 16, 19/19): policy and audit only; no GitLab or Kubernetes provider.

What the dev cluster shows (read-only checks, 2026-12-29):

- LiteLLM v1.115.0 answers `/v1/mcp/server`. It holds one server, `artifacts`, with `allow_all_keys: true`. No GitLab or Kubernetes server.
- GitLab 19.7.0-ce: the MCP endpoint answers 401 without a token. PoC 56 (2026-12-30) minted a read-only PAT by impersonating the test user with the admin token from the secrets file (the token itself is not printed).
- Warden v0.23.0 runs, unsealed, not used for MCP.
- agentgateway is not deployed in the cluster.

## Decision Drivers

* Z-INV-1: the host or team owner decides what runs and what is reachable, not the agent.
* Z-INV-4: the upstream token never enters the sandbox; each call is checked against one grant.
* Z-INV-6: a removed grant ends access within the token lifetime.
* Read-only is enforced by the upstream credential (GitLab token permissions, Kubernetes RBAC). MCP server flags are a second layer.
* Fewest moving parts for a user: one endpoint in the sandbox, one place that grants.

## Considered Options

* **A. LiteLLM as the one front door.** Already deployed. Needs Postgres for per-key lists. The sandbox would reach the team LiteLLM, so every workspace depends on it.
* **B. agentgateway with SPIRE in front of each server.** Strongest identity. Needs SPIRE, zero-cp and agentgateway for one read tool.
* **C. zero's host-side proxy as the one front door; LiteLLM and agentgateway as optional upstreams behind it.** The sandbox sees one endpoint, zero's. The grant lives in zero's workspace policy (ADR 0082, 0087). The sandbox key is a bearer that names the workspace's tools.
* **D. Warden as the broker for all paths.** Needs GitLab and Kubernetes providers that are not proven.

## Decision Outcome

Accepted (2026-12-30): **option C.** zero's host-side proxy is the only MCP endpoint a sandbox can reach. It is one decision with three entry points:

1. **Sandbox.** The sandbox gets one server name and URL per granted server, both from zero's proxy at `host.openshell.internal:<port>`. It never gets an upstream URL, token or LiteLLM master key. Its bearer key names the workspace's tool list; it carries no per-request identity (Findings 7).
2. **Upstream per server, set in the workspace policy (`via:`).** `direct`: zero calls the GitLab or Kubernetes MCP server with a host-side token. `litellm`: zero forwards to LiteLLM's MCP endpoint (ADR 0055, existing code). `agentgateway`: zero forwards to agentgateway, which checks identity (PoC 15/37 shape). Only `direct` and `litellm` are in code today; `agentgateway` is opt-in and waits for its PoC.
3. **Users outside a sandbox** may also use the other two entry points directly: `litellm.localhost` with their own LiteLLM key (path 1), and the agentgateway URL (path 3). They use the same server definitions. This is a convenience, not a second grant system.

Rules:

1. **Sandbox (only).** The sandbox gets one server name and URL per granted server, from zero's proxy. "One front door" applies to sandboxes only. The sandbox never gets an upstream URL, an upstream token, or the LiteLLM master key. zero holds a per-workspace LiteLLM key (`/key/generate`, `internal/model/litellm/provider.go`); the sandbox never gets it. The sandbox's bearer key names the workspace's tool list and carries no per-request identity (Finding 7).
   - **Network model (checked in code).** `127.0.0.1` inside a sandbox is the sandbox itself, not the host. A sandbox reaches zero's host services as `host.openshell.internal` (`core.SandboxHost`) on fixed ports: the gate on 18095 (`internal/zero/gate.go`), the MCP relay on its own port 18097 (#468: the forge's credential binding is on 18095 only), and the LiteLLM proxy on 18096 (`internal/model/litellm/litellm.go`). Each reachable address is a `GrantEndpoint` (`internal/core/types.go`). zero's own listeners bind `127.0.0.1` on the host.
   - **Upstream ports must not be reachable from a sandbox**: kubernetes-mcp-server (18093), LiteLLM's MCP entry, agentgateway (18091). Why it should hold: none is a `GrantEndpoint` of any sandbox, and the kube server binds loopback (`bind_address = "127.0.0.1"`). **Unproven**: no run has checked it. PoC D tests it (step 5).
2. **Upstream per server, set in the workspace policy (`via:`).** `direct`: zero calls the GitLab or Kubernetes MCP server with a host-side token. `litellm`: zero forwards to LiteLLM's MCP endpoint (ADR 0055, existing code). `agentgateway`: zero forwards to agentgateway (PoC 15/37 shape). Only `direct` and `litellm` are in code or planned; `agentgateway` is opt-in and waits for its PoC.
3. **Users outside a sandbox** may call `litellm.localhost` with their own LiteLLM key, or the agentgateway URL, using the same server definitions. These are not the sandbox front door and get no sandbox grant.
4. **Upstream credentials stay on the host.** GitLab: a fine-grained personal access token per workspace with the MCP tool resource (Execute) and read-only permissions on the resources the tools read. Not a `mcp`-scope OAuth token, not a legacy PAT (the endpoint refuses legacy PATs; the `mcp` OAuth scope is not checked per action, see Finding 3). Kubernetes: a ServiceAccount bound to the built-in `view` ClusterRole, token from `kubectl create token --duration`. Tokens come from an env var name (`token_env`) or a file the host owns, never a committed config.
5. **Read-only is enforced twice:** by the upstream credential (GitLab permissions, Kubernetes RBAC) and by the MCP server (kubernetes-mcp-server `read_only = true` and `denied_resources`; GitLab `X-Gitlab-Mcp-Server-Read-Only: true`). The server settings alone are not a control.
6. **Per workspace, an explicit tool list.** The list lives in the workspace policy (ADR 0082 `policy`, ADR 0087 rule 3). A role picks a subset (ADR 0087 rule 5). Empty list = no tools, fail closed.
7. **MCP servers run on the host or in the cluster, never in the sandbox** (#379).
8. **One server definition for all paths.** One block per server (name, URL, transport, `token_env`, tool list). zero writes it for each upstream in that upstream's syntax.
9. **Warden is evaluated, not adopted.** It is a candidate broker for the `direct` path after its GitLab and Kubernetes providers pass a PoC. Phase 1 does not depend on it.

### Path summary

| Path | Who serves it | Sandbox sees | Upstream token | Identity | Built in zero |
|---|---|---|---|---|---|
| Front door (zero) | zero's host-side proxy (ToolProvider) | server name + URL at `host.openshell.internal:<port>` | host env / state, never sandbox | sandbox bearer key, one per workspace | no (new listener; PoC first) |
| `via: litellm` | LiteLLM MCP gateway behind zero | same as front door | LiteLLM `mcp_servers` entry (`os.environ/`) | LiteLLM key per workspace | partly (ADR 0055) |
| `via: agentgateway` | agentgateway behind zero | same as front door | gateway backendAuth | SPIFFE ID or tool key (PoC 37) | no (opt-in) |
| Direct: litellm.localhost | LiteLLM | user's own LiteLLM key | LiteLLM env | LiteLLM key | yes (team stack) |

## Consequences

* (+) The sandbox learns one endpoint and one grant model. Adding an upstream does not change the sandbox.
* (+) No GitLab, Kubernetes or LiteLLM master credential in any sandbox or repo.
* (-) zero's proxy is a new listener to build and keep up, and it adds a sandbox-reachable address that must be the only one. Path 2 has no per-request identity beyond the sandbox key (unproven, see Findings 7).
* (-) The GitLab token is a long-lived secret on the host until rotated; the Kubernetes token is bounded only if created with `--duration`.
* (~) Phase 1 proves the chain with read tools only. No write tools exist, so the write path is untested by design.

## Confirmation

Accepted 2026-12-30 (owner approval). Accepted is not built and not live-proven. Done: PoC A (55, 20 PASS on kind-stack, 2026-12-29), PoC B (56, 10 PASS on GitLab 19.7.0), PoC C (57, 18 PASS on LiteLLM v1.115.0). Not done: PoC D (front door, step 5), any zero code for steps 6-8, the agentgateway path, the service-user PAT, and the unproven findings (7, 8, and the per-tool read permissions in 3). PoC 55 and 56 were not re-run for this acceptance: 55 needs the kind-stack cluster, 56 needs the admin secrets; only the offline guard test of 56 was run (PASS). This ADR closes nothing: #419 stays open until its DONE list is checked. Threat rows P47–P56 in `docs/attack-paths.md`. No path is claimed live until its PoC runs. Step list: `docs/mcp-access-examples.md` section 9.

## Findings (sources; "unproven" = not checked in this run)

1. **kubernetes-mcp-server** (docs/configuration.md on main): `read_only`, `denied_resources` (`[[denied_resources]]` with group, version, kind), `disable_destructive`. The file says validation and confirmation are "best-effort guardrail[s]" that "do not change the cluster permissions of the identity". The `read_only` semantics ("keeps tools with `readOnlyHint=true`, which can still read any object") come from the examples doc and the Cluster authorization section, which was not re-read: **unproven here**. Local run: v0.2.0 lists 14 read tools with `read_only = true` (examples doc, REAL, 2026-12-29).
2. **Kubernetes `view` excludes Secrets** (Kubernetes RBAC docs, user-facing roles): "This role does not allow viewing Secrets". Also checked on the dev cluster: no Secret rule in `view` (REAL). So "`view` minus Secrets" is just `view`.
3. **GitLab MCP endpoint** (GitLab docs, MCP server, GitLab 19.7): accepts an OAuth token with the `mcp` scope or a fine-grained PAT with the MCP tool resource (Execute). Legacy PATs, project and group tokens are refused. A fine-grained PAT must also hold the permission of each resource a tool changes (e.g. Merge Request: Create for `save_merge_request`). The `mcp` OAuth scope is not checked against per-action permissions. Missing read permission returns null fields; missing write permission usually fails. Server header `X-Gitlab-Mcp-Server-Read-Only: true` (19.7) filters the list and rejects non-read calls: a filter, not a credential. PoC 56 (19.7.0) proved the permission names a fine-grained PAT must hold: `execute_mcp_tool` (User boundary), `read_code`, `read_merge_request`, `read_project` (All memberships). Names are the assignable ones; `READ_CODE` gives a 500 (see Finding 10). Read-only header hides `save_`/`delete_` tools; writes are refused. **Unproven:** the exact read permission set needed per tool beyond these four.
4. **MCP authorization spec 2025-11-25** (modelcontextprotocol.io, Authorization): MCP servers MUST validate tokens issued for them as the audience (RFC 8707). MCP servers MUST NOT accept or transit any other tokens. MCP clients MUST NOT send tokens to the server other than ones issued by the server's authorization server. So zero must not pass the sandbox's bearer through to GitLab or Kubernetes.
5. **LiteLLM MCP** (docs.litellm.ai, MCP config reference): `mcp_servers` with `url`, `transport: http`, `auth_type: bearer_token`, `auth_value: os.environ/NAME` (verified). `allow_all_keys: true` makes a server available to every key (verified). Stdio is off unless the proxy's process environment has `LITELLM_ENABLE_MCP_STDIO=true`; config or database settings do not switch it on (verified). Per-key lists (`object_permission.mcp_servers` and `mcp_tool_permissions`): **proven on v1.115.0 by PoC 57** (see Finding 10); PoC 27 covers v1.110.3 (17 PASS).
6. **agentgateway** field names (`mcp.port`, `policies.jwtAuth`, `policies.extAuthz`, `mcpAuthorization.rules`, `targets[].mcp.host`, `backendAuth.key.expression`): taken from PoC 15 and PoC 37 files that ran (PoC 37: 35/35 PASS). Checked against the agentgateway docs: **not in this run** (the docs page fetch did not return the names).
7. **Sandbox key** is a bearer. zero's code (`mcpproxy.go`) says "the sandbox's proxy key names the entry and the tools". LiteLLM documents the `x-litellm-end-user-id` header for tracking, not authentication. So a sandbox request carries no per-request identity beyond the key: **the bearer claim is from code; the LiteLLM side is unproven here.** ADR 0084 rule 3 ("identity per sandbox") is therefore an open claim until PoC 37-style tests run on the front door.
8. **Egress rules.** ADR 0084 has no egress rule; its rule 2 says the tool credential never enters the sandbox. The egress rules are ADR 0049 point 5 ("Network: egress rule") and ADR 0082 (`policy.network.allow`: "the egress hosts"). Whether the MCP host is kept out of `network.allow` is **unproven**; a PoC must check it.
9. **Warden 0.23.0**: PoC 16 19/19 (policy, identity, audit, local). No GitLab or Kubernetes provider proven.

## More Information

* Supersedes nothing. Narrows #297's stdio question (not for phase 1).
* #379 (stdio rule) is answered as "never in the sandbox". ADR 0087 rule 6 (remote https only) is consistent.
* Number 0098: main ends at 0096; PR #418 holds 0097 (CLI layout; checked 2026-12-29 with `gh pr view 418`).

10. **PoC 56 and PoC 57 (2026-12-30, ADR step 3 and 4).**
   - **LiteLLM per-key grants** (PoC 57, v1.115.0, 18 PASS): a grant is set in `object_permission` (`mcp_servers`, `mcp_tool_permissions`) and the server has `allow_all_keys: false`. The grant is stored; `/key/info` and the `/key/generate` response do **not** echo it, so read it with `/key/list?return_full_object=true`. A key with no grant is refused (`access_denied`). A tool outside `mcp_tool_permissions` is refused at the proxy. The refusals come from the proxy; the kube server's log does not record tool calls, so the PoC does not prove the server was never reached.
   - **GitLab fine-grained PAT** (PoC 56, 19.7.0, 10 PASS): the mint takes assignable permission names only (`execute_mcp_tool`, `read_code`, `read_merge_request`, `read_project`). `READ_CODE` or other unknown names give "Internal server error" (the log says "granular scope permissions must be a valid json schema"). The `X-Gitlab-Mcp-Server-Read-Only: true` header hides `save_`/`delete_` tools (a positive control without the header lists them), and a write is refused by the token itself. The header is a filter, not a credential (Finding 3).
   - **Long-lived read-only PAT:** PoC 56 mints from a short-lived impersonation token (revoked after the mint) and revokes the PAT on cleanup. A PAT for a service that runs for long should come from a dedicated service user (not a person and not an admin), so its scope and its revocation are not tied to someone's account. Not run: the service-user setup.

11. **Status note (2026-12-30).** ADR 0098 is accepted. ADR 0105 (LiteLLM, being written on branch `litellm-pr1-adr-poc`, not on main) may supersede parts of the LiteLLM path in rules 1, 2 and 5 and the LiteLLM row of the path table. Not checked here: 0105 is not on main. Its text decides; this ADR is not edited for it.
