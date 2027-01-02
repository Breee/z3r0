---
status: proposed
date: 2027-01-02
deciders: bree
requirements: [Z-INV-1, Z-INV-4, Z-INV-6]
---

# 0110. GitLab MCP sign-in by OAuth, separate from glab; supersedes ADR 0098 rule 4

Refers to #419, ADR 0038, 0098, 0099, 0101, 0105.

> Supersedes ADR 0098, decision 4, the upstream-credential rule for GitLab. Rules 1-3 and 5-9 of 0098 stand.

## Context and Problem Statement

ADR 0098 rule 4 says the GitLab MCP token is a fine-grained personal access token per workspace, and that an `mcp`-scope OAuth token is not used. The GitLab host now publishes MCP OAuth metadata: RFC 8414 discovery, protected-resource metadata for `/api/v4/mcp` (scope `mcp`), dynamic client registration, and PKCE S256 (checked on gitlab.localhost, 2027-01-02). The owner asked for one sign-in that covers both the forge and MCP, with the tokens kept apart.

## Decision

1. **GitLab MCP token = OAuth access token, scope `mcp`.** zero signs in as an MCP client: discovery, dynamic registration (`token_endpoint_auth_method none`), PKCE S256, `resource` = `https://<host>/api/v4/mcp` (RFC 8707). The sign-in runs on a loopback redirect (`127.0.0.1`); when the browser cannot reach it, the user pastes the address it ends on.
2. **Two sign-ins, two tokens.** `zero auth login gitlab` runs glab's login first (skipped when already signed in), then the MCP sign-in. `zero auth status gitlab` shows both; `zero auth logout gitlab` removes both. The relay never uses glab's token and glab never reads the MCP token.
3. **Storage.** The MCP refresh token lives in the OS keyring only (service `zero-mcp-gitlab`, account = host). No file fallback. The access token is not stored.
4. **Refresh.** `zero auth token --hostname H` refreshes under the cross-process lock (ADR 0105) and prints a fresh access token. It is wired through the existing `mcp_tokens.<server>` hook (ADR 0099): no policy schema change, no relay refresh.
5. **Drift.** The issuer and token endpoint are stored at sign-in. A refresh that finds other ones is refused (changed host metadata ends the session until the user signs in again).
6. **Redirects and state.** No HTTP redirect is followed on any OAuth call. A callback or pasted address with a different `state` is refused.
7. **Read-only header** `X-Gitlab-Mcp-Server-Read-Only: true` is set by the relay on every upstream call; the sandbox cannot turn it off. It is a filter, not a credential (ADR 0098 rule 5 stands).
8. **Relay allowlist.** Unchanged from ADR 0098: tools/call only for granted tools; batches and unknown methods refused.
9. **Warning at login.** The login output says the token carries the user's full rights on the host (`scope mcp`), and that zero uses it read-only but the host does not enforce that.
10. **Changes need re-approval.** A change of URL or tool allowlist is a policy change and needs approval as before (ADR 0082).

## Consequences

* (+) No long-lived PAT to create and rotate by hand; the sign-in is the same one the user already uses.
* (-) The token has the user's full rights on the host, not a scoped permission set. The read-only header is the only limit in zero. This is the trade-off the owner accepts; the login output says so.
* (-) Depends on the host publishing MCP OAuth metadata; an older host fails at discovery with the reason.

## Confirmation

Unit tests in `internal/mcpauth` (issuer drift, foreign endpoint, plain http, state mismatch, token redirect, error bodies never carry tokens, refresh stays on the stored endpoint, logout clears the keyring) and `internal/mcprelay` (read-only header), and `internal/zero` (partial failure names the retry; status names the missing half). Live check against gitlab.localhost: see the PR.
