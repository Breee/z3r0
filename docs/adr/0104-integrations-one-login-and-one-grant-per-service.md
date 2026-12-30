---
status: accepted
date: 2026-12-30
deciders: bree
requirements: [Z-INV-1, Z-INV-4, Z-INV-6]
---

# 0104. Integrations: one login and one grant per service

Refers to #491 (umbrella), #492 (GitLab), #493 (Grafana), #494 (Kubernetes), #133 (Warden), PR #509 (Warden verdict), ADR 0020, 0038, 0055, 0084, 0087, 0098, 0099, 0101.

## Context and Problem Statement

zero talks to GitLab, Grafana and Kubernetes for agents. Each has its own path today, and only GitLab has code:

- Login: `zero auth login` drives `glab` only (`internal/zero/auth.go`). Nothing for Grafana or Kubernetes.
- Tokens: GitLab gets a per-workspace token minted from the user's glab session (`internal/forge/gitlab/gitlab.go`, `Mint`). Two paths use it today: the model-proxy tool path (ADR 0055) and the MCP relay (ADR 0098).
- Tools: `core.ToolProvider` (ADR 0084) gives a workspace its tools. Only `mcpProvider` exists.
- Roles: none in code. A role is a named subset of a workspace's tools (ADR 0087 rule 5, not built).

The owner has agreed the model: **the user signs in once per service. zero then mints a short-lived, narrow token per workspace. The token stays outside the sandbox and zero renews and revokes it.** This ADR fixes the shape of that model across the three services. It does not build it.

Pre-release: breaking changes are allowed. Old names are removed, not aliased.

## Decision Drivers

* Z-INV-4: no upstream token enters the sandbox. The sandbox gets a tool name and a relay URL.
* Z-INV-6: a removed grant ends access within the token lifetime.
* P2: one way to do a thing. One login shape and one grant shape for all services.
* P4: a user runs one login per service and then `zero up`.
* Remote later: the same interfaces must work when zero runs on another host.

## Considered Options

* **A. Per-service code.** Each service gets its own login and token code. Fast for one service, three ways to do the same job.
* **B. One interface per concern.** One login interface, one grant interface (`ToolProvider`), one token record (`core.MintedToken`). Each service is one implementation.
* **C. An external broker (Warden) for all services.** Warden is not released with the features we need (see Warden below). Rejected for now.

## Decision Outcome

Chosen option: **B**, because it adds one small set of interfaces that already exist in part (`ToolProvider`, `MintedToken`, `core.MCPServer`), and each service fits behind them.

### Interfaces (proposal, names may change in the build)

1. **Login** (host side, per service). `zero auth login <service>` asks for a URL only where the service needs one, and offers only the methods that service supports. Methods are per service, never a method the service does not have. Web login is preferred where offered; a token is always allowed.
2. **Grant** (`core.ToolProvider`, extended). `Grant(ws)` becomes `Grant(ws, scope)`, where `scope` holds the workspace's roles resolved to tools (and Kubernetes namespaces). It returns only the relay name and URL (`core.ToolServer`). It never returns a token.
3. **Token** (`core.MintedToken`, existing). Each mint returns a secret, an ID, a name and an expiry. The secret stays on the host. The ID is what revoke uses. This is the same record zero already uses for GitLab.
4. **Relay.** One host-side relay per service, behind zero's MCP relay (ADR 0098 rule 1). The relay adds the minted token. Nothing else reaches the sandbox.

Why this is enough for remote later: nothing in the interfaces names a local path, a local socket or a keyring. Login, mint and revoke are calls with a host argument. A remote zero changes who makes the call, not the interface.

### Per service

| | Sign in once (login) | Minted per workspace | Narrowing |
|---|---|---|---|
| GitLab | glab session (web or token, as today; ADR 0038) | fine-grained PAT, MCP Execute plus read permissions, selected projects (ADR 0055, 0098) | PAT scope and tool list |
| Kubernetes | the user's kubeconfig (exec plugin or token) | ServiceAccount token, short-lived (`kubectl create token --duration`, ADR 0098) | RBAC: RoleBinding per namespace, or ClusterRoleBinding if no namespace |
| Grafana | SSO web login or token (see open decisions) | service-account token, minted by zero if Grafana allows, otherwise pasted by an admin | Grafana role of the service account; tool list |

### Roles

A role names tools and, for Kubernetes, a cluster role and namespaces. Tool choice uses agentgateway's `mcpAuthorization` CEL syntax over `mcp.tool.name` and `mcp.tool.target` (source: agentgateway docs; unverified in this repo, see Confirmation). Rules:

1. Roles only allow. No `deny` or `require` rules in this design.
2. No rule looks at tool call arguments. Namespace limits come from RBAC, not from CEL.
3. A workspace's effective tools are the union of its roles.

### Config and secrets

* Team config (git, ADR 0089): `integrations.<name>` (type, URL) and `roles.<role>`. A workspace names its roles.
* Personal file (`local.yaml`, ADR 0099): the login method used and machine-local detail (for example a kubeconfig context).
* No token in either file. Tokens come from the OS keyring or a personal command (`mcp_tokens.<name>`, ADR 0099, existing).

### Breaking changes (named, not kept)

* `policy.mcp_servers` and `policy.tools` in their current form.
* The model-proxy (LiteLLM) tool path for GitLab (ADR 0055). Its tool token and proxy entry go.

Amends ADR 0055 (tool path, superseded: status line changed) and ADR 0098 (Kubernetes and GitLab paths, still proposed: amendment note added).

### Warden (PR #509 verdict)

Warden is not a dependency. PR #509 verdict (owner-facing text in that PR): wait for the next Warden release that has git branch rules, and do not depend on it. This design follows that: it does not need Warden. Warden stays an option behind the same interfaces (ADR 0098 rule 9, #133). Unverified here: Warden's release contents (not checked in this run).

### Consequences

* (+) One login shape and one grant shape for three services.
* (+) The sandbox learns nothing new: a name and a URL.
* (-) zero holds a long-lived login per service on the host. A minted token is short-lived, the login is not.
* (-) Kubernetes: zero needs rights to create ServiceAccounts and bindings. That is a strong right on the cluster. Unverified what minimum is enough.
* (-) Grafana: minting a service-account token from zero is unverified (see Confirmation).
* (~) Kubernetes MCP through the relay is blocked (#448, open). Kubernetes is not "done" until #448 is.

## Decisions (accepted)

The owner approved PR #514 with all eight recommendations below. Each is now the decision.

1. **GitLab token lifetime: 2 days.** Keep the code (`gitlab.go`, 2 days). ADR 0020's "next day" text is corrected (see ADR 0020, amended 2026-12-30). GitLab token dates are day-granular.
2. **Kubernetes identity: ServiceAccount by default.** A user's own identity per workspace is used only when chosen per workspace.
3. **Grafana sign-in: zero's own OIDC flow.** No fork of `gcx`. PR grafana/gcx#1781 is a reference only.
4. **Grafana token source: paste-from-admin is the fallback only.** It is shown as the fallback in `zero auth status`.
5. **Grafana identity in MCP: not relied on.** The Grafana token is a service-account token until tested.
6. **Kubernetes MCP: decided after the Grafana tests.** Kubernetes MCP is not built first.
7. **ADR 0055 tool path is superseded; ADR 0098 is amended.** 0055's model-proxy tool path (tool token and proxy entry) goes. 0098's Kubernetes and GitLab paths are amended as above. ADR 0055's status line changes to show the supersede; ADR 0098 stays proposed and gets an amendment note.
8. **Phase 2** (identity and credentials), the phase whose exit check is the credential-layer ADR.

The former open-decision list is kept below as the record of the question.

## Open decisions for the owner (answered, see Decisions)

Each is one line with a recommendation. Answered by the owner; see Decisions above.

1. **GitLab token lifetime.** Code mints 2 days (`gitlab.go:307`); ADR 0020 says "next day". Recommend: keep 2 days, correct ADR 0020's text (GitLab dates are day-granular).
2. **Kubernetes identity.** ServiceAccount from login (default) or the user's own identity per workspace? Recommend: ServiceAccount by default; own identity only when chosen per workspace.
3. **Grafana sign-in.** Use a fork of `gcx` (PR #1781 code; upstream closed it) or zero's own OIDC flow? Recommend: zero's own flow, reusing PR #1781 as the reference, so no dependency on a fork.
4. **Grafana token source.** If zero cannot mint a service-account token for a non-admin user, is pasting an admin-made token acceptable? Recommend: yes, as the fallback only, and shown as such in `zero auth status`.
5. **Grafana identity in MCP.** Does the Grafana MCP forward the user's ID token? Recommend: do not rely on it; treat the Grafana token as a service-account token (as in the table) until tested.
6. **Kubernetes MCP needed at all?** Recommend: decide after Grafana tests cover the "what happened in the cluster" case; do not build Kubernetes MCP first.
7. **Supersede or amend ADR 0055 and 0098.** Recommend: supersede 0055's tool path; amend 0098 (it is still proposed).
8. **Phase.** Recommend: Phase 2 (identity and credentials), as the credential-layer ADR is its exit check (`ai-docs/phases.md`).

## Confirmation

Docs only. This ADR is checked by `scripts/adr-index.sh --check` (`make adr-check`). Nothing is built.

Unverified (must be checked before the build starts):

* agentgateway `mcpAuthorization` CEL field names (ADR 0098 Finding 6: not checked against docs in that run).
* Grafana: a zero-minted service-account token for a non-admin user. Needs `fixed:roles:reader` plus `fixed:serviceaccounts:creator` (Grafana docs); not tested. Grafana has no user PATs (grafana/grafana#131811, open).
* Grafana MCP forwarding of the user's identity (#493).
* Minimum Kubernetes rights zero needs to create ServiceAccounts and bindings.
* Whether a read-only GitLab PAT per workspace is enough for each tool (ADR 0098 Finding 3, "unproven").
* Relay to a Kubernetes MCP server: blocked (#448, open).

## More Information

* Owner-agreed model: #491 (issue body, "Agreed design" and token model).
* Current code: `internal/zero/auth.go`, `internal/zero/mcpproxy.go`, `internal/zero/mcprelay.go`, `internal/mcprelay`, `internal/core/interfaces.go`, `internal/core/types.go` (`MintedToken`), `internal/core/mcpserver.go`.
* Grafana: PR grafana/gcx#1781 (closed upstream, 2026-12-10) is the reference for OIDC web login; issue grafana/gcx#913 and PR #914 chose exec-credential auth upstream.
* Warden: #133, PR #509.
