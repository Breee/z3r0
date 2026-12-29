---
status: proposed
date: 2026-12-29
deciders: bree
requirements: [Z-INV-1, Z-INV-4, Z-INV-6]
---

# 0098. GitLab and Kubernetes MCP, read-only, on three paths

Refers to #297, #379, #178, #133, ADR 0043, 0049, 0055, 0084, 0087, 0093.

## Context and Problem Statement

The first step is two MCP servers, read-only: GitLab and Kubernetes. A user must reach them three ways: through the team LiteLLM (`litellm.localhost`), locally through zero, and through agentgateway. The sandbox is untrusted. No long-lived credential may sit in it. MCP servers never run in the sandbox (#379).

The repo already has the pieces, proven in PoCs but not in zero's code:

- PoC 15 (GitLab's endpoint behind agentgateway, 32/32) and PoC 14 (kubernetes-mcp-server behind agentgateway, 25/25): both need SPIRE and zero-cp.
- PoC 27 (GitLab's endpoint behind LiteLLM, 17 PASS, LiteLLM v1.110.3): per-key tool lists, one upstream token per server entry.
- PoC 16 (Warden 0.23.0, 19/19 local): MCP tool filtering and identity, no GitLab or Kubernetes yet.

What the cluster shows (checked read-only on the dev cluster, 2026-12-29):

- LiteLLM v1.115.0 runs (`litellm` namespace), with `/v1/mcp/server` answering. It holds one server, `artifacts` (`allow_all_keys: true`). No GitLab or Kubernetes MCP server is registered.
- GitLab 19.7.0-ce runs in the `gitlab` namespace behind the ingress. Its MCP endpoint answers 401 without a token (the well-known metadata answers 200). The admin token in `~/.config/stack/secrets.env` is **revoked** (`invalid_token`); it was not used further. A fresh token is needed for any live run.
- Warden v0.23.0 runs in the `warden` namespace, unsealed, not yet used for MCP.
- agentgateway is not deployed in the cluster. Its PoCs ran as host or podman processes.
- SPIRE runs (`spire-server-0`), but the identity path zero uses on a laptop is ADR 0068 (local CA), not this cluster.

## Decision Drivers

* Z-INV-1: the host or team owner decides what runs and what is reachable, not the agent.
* Z-INV-4: the token never enters the sandbox; each call names one identity.
* Z-INV-6: a removed grant ends access within the token lifetime.
* Read-only is enforced by the credential (token scope and RBAC), not by the MCP server's `read_only` flag, which is best-effort (see Findings).
* Fewer moving parts: one way to define a server, one way to grant it.

## Considered Options

* **A. LiteLLM MCP gateway as the one front door for every path.** The dev cluster already runs it. Per-key `mcp_servers`; upstream token in a server entry. Needs LiteLLM and a database.
* **B. agentgateway with SPIRE in front of each MCP server.** Strongest identity (SVID per sandbox). Needs SPIRE, zero-cp, agentgateway: three services for one read tool.
* **C. zero's own host-side MCP proxy (`ToolProvider`, ADR 0084).** No new service; grant per workspace; no SPIRE. Needs a new listener and a sandbox identity without SPIRE (ADR 0090).
* **D. Warden as the broker for all three paths.** Warden already filters MCP tools by identity and audits denials (PoC 16). Needs a GitLab and Kubernetes provider to be proven; the docs say the GitLab provider chains a root credential per request.

## Decision Outcome

Proposed: **one server definition, read-only, behind the path that the user picks; the default is the LiteLLM path** (option A, plus C's grant model for the local path). Details:

1. **Upstream credentials live in the MCP host, never in the sandbox.** GitLab: one fine-grained token per workspace with read scopes only; the exact scope set per tool is to be checked on GitLab 19.7 (PoC 15 found GitLab checks one permission per tool). Kubernetes: a ServiceAccount bound to the built-in `view` ClusterRole **minus Secrets**, or a namespaced Role (see the threat notes in the examples doc). The token is read from an env var or a file the MCP host owns, never written into a config that is committed.
2. **Read-only is enforced twice:** by the credential (GitLab scope, Kubernetes RBAC) and by the MCP server (`read_only = true`, `denied_resources` for Secret). The server flag alone is not a control.
3. **Per sandbox key, an explicit tool list.** LiteLLM: `mcp_servers` per key (PoC 27). zero's grant model: the list in the workspace policy (ADR 0087 rule 3). Empty list = `no-mcp-servers`, fail closed.
4. **MCP servers run on the host or on the host or in the cluster, never in the sandbox** (#379).
5. **The same server definition for all three paths.** The config shape is one file per server (name, URL or command, token env name, tool list). LiteLLM, zero and agentgateway each take it in their own syntax. Only the path differs.
6. **Warden is evaluated, not adopted yet.** It is the candidate broker for the GitLab path (PoC 16 proves policy; GitLab and Kubernetes providers not yet proven). Phase 1 does not depend on it.

### Path summary

| Path | Who serves it | Sandbox sees | Token location | Identity | Needs |
|---|---|---|---|---|---|
| 1. LiteLLM (`<litellm host>`) | LiteLLM MCP gateway (team proxy) | one endpoint, key placeholder | LiteLLM env / server entry | LiteLLM key per sandbox | stack LiteLLM (Postgres for per-key lists) |
| 2. zero local | zero's host-side proxy (ToolProvider) | server name + URL | zero state, host side | sandbox key (ADR 0090) | zero only |
| 3. agentgateway | agentgateway in front of the MCP servers | URL + SVID/JWT | gateway backendAuth / zero-cp | SPIFFE ID (ADR 0093) | agentgateway, SPIRE, zero-cp |

Warden (option D) is a later replacement for path 2 or 3's token broker, if its GitLab and Kubernetes providers pass the PoC.

## Consequences

* (+) One read-only definition per server; three entry points, each small.
* (+) No GitLab or Kubernetes credential in any sandbox or in a repo.
* (-) Path 1 needs a database and LiteLLM's per-key lists; path 3 needs SPIRE. Path 2 has no identity beyond the sandbox key.
* (-) The GitLab token is a long-lived secret on the host until rotated; the Kubernetes token is a ServiceAccount token (use a bounded `kubectl create token --duration`).
* (~) Phase 1 proves the chain with the MCP servers; no write tools exist, so the write path is untested by design.

## Confirmation

Not accepted until each path has a PoC run (see the step list in `docs/mcp-access-examples.md`). Threat rows P47–P55 in `docs/attack-paths.md`. Each row in the path summary becomes a checked box. No path is claimed live until its PoC prints PASS.

## Findings from research (sources in the examples doc)

1. kubernetes-mcp-server: `read_only`, `disable_destructive`, `toolsets`, `denied_resources` are "best-effort guardrails" (docs/configuration.md, Cluster authorization). `read_only` keeps tools with `readOnlyHint=true`, "which can still read any object that identity can get, including Secrets". RBAC on the identity is the control. A built-in `view` ClusterRole has no Secret rule (checked on kind-stack).
2. kubernetes-mcp-server v0.2.0 (released 2026-12-07) with `read_only = true` lists 14 read tools with no cluster (real output in the examples).
3. MCP authorization spec 2025-11-25: MCP servers MUST accept only tokens issued for them (audience, RFC 8707); MUST NOT pass through the client's token upstream; stdio SHOULD NOT use the OAuth flow and reads credentials from the environment.
4. LiteLLM MCP docs: stdio is off unless `LITELLM_ENABLE_MCP_STDIO=true` in the proxy's process environment; `allow_all_keys: true` makes a server available to every key; `auth_type: bearer_token` and `oauth2_token_exchange` exist; per-key lists via `/key/update`.
5. agentgateway: PoC 13/14/15 show `jwtAuth`, `extAuthz` (zero-cp) and `mcpAuthorization` work; no agentgateway in the cluster yet.
6. Warden 0.23.0: PoC 16 19/19 locally (policy, identity, audit). Its GitLab provider needs GitLab 19.2+ for fine-grained PATs. Warden announced a git branch/tag gate on main (not in v0.23.0); that gate is not in scope here.

## More Information

* Supersedes nothing. Narrows #297's open question on stdio (not for phase 1).
* Open: #379 (stdio rule) is answered here as "never in the sandbox"; ADR 0087 rule 6 still says remote https only, which is consistent.
* Number 0098: main ends at 0096; open PR #418 holds 0097 (CLI layout). Checked 2026-12-29 against open PRs.
