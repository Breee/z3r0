---
status: proposed
date: 2026-12-30
deciders: Julian Wachter (owner)
requirements: []
---

# 0105. Use an external LiteLLM: native sign-in and one narrow key per sandbox

## Context and Problem Statement

zero bundles LiteLLM as a container set (compose, Postgres, a health loop, a
disk check, a `/llm/` page proxy). Its keys, users and provider logins live in a
service zero runs and maintains. The owner has decided to remove the bundled
stack and use an external LiteLLM instead, the one at `llm.example.com`
(v1.115.0). zero signs the user in to it and mints one narrow key per sandbox on
the host, so the sandbox never sees the user's token.

This ADR decides the sign-in, the key path, where the credential is stored, and
what the MCP relay, endpoints and doctor do with an external proxy. It is
proposed; the code follows in two stacked changes (ADR 0105 PRs 2 and 3).

## Decision Drivers

* Z-INV-1 to Z-INV-6 (`docs/architecture/02-core-security-invariants.md`): the
  sandbox never holds a long-lived credential; the key is narrow; revocation
  works without the workstation's cooperation.
* The owner's rules: native PKCE (no `lite` CLI), no hack, no compatibility
  code, no migration.
* The real behaviour of the proxy, measured on a disposable stand-in (PoC 58).

## Considered Options

* A. Keep the bundled stack and add a login to it.
* B. Share the user's token with each sandbox.
* C. Native PKCE sign-in on the host; zero mints one narrow key per sandbox with
  the user's token; the sandbox gets a placeholder or identity grant (chosen).
* D. A key the user pastes into a file, used forever (rejected: no narrowing, no
  rotation, no per-sandbox revocation).

## Decision Outcome

Chosen option: C, because it is the only option where the user's token never
leaves the host and each sandbox's key is narrow and revocable at the proxy.

The flow:

1. `zero auth login litellm` runs PKCE natively: discovery
   (`/.well-known/litellm-cli-auth`, contract 1, issuer equal to the endpoint
   origin, S256), dynamic registration (public client, loopback redirect), the
   browser sign-in, the code, and the token exchange with `resource`. It refuses
   any redirect on the token, register and revoke calls. The refresh token is
   stored before use; a refresh rotates it. Logout and re-login revoke the old
   tokens.
2. A second option takes a token from a 0600 token file the user names with
   `--token-file` (never team config, the repo, argv, or logs). zero runs no
   command for it. It goes through the same code
   path after it has the credential.
3. Per sandbox, zero mints a key on the host with the user's token. zero sets the
   model list itself (the proxy does not refuse an ungranted model at mint), and
   caps the duration itself (the proxy accepted a 900-day key). The key is deleted
   on `zero rm` and when a workspace loses its models.
4. The sandbox holds a placeholder or an identity grant, never the key; the key
   is put on the way to the proxy only (as today, ADR 0068, PoC 20/42).

### Z-INV table

| Invariant | Holds, weaker, or lost | Evidence |
|---|---|---|
| Z-INV-1 (agent not trusted; endpoint URL and key command not settable by repo or sandbox; https only unless allow_http; no TLS skip; no redirect carrying the key) | Holds for the design; the endpoint is settable only in the user's `local.yaml` (a team `config.yaml` that names it is refused: `TestTeamLiteLLMRefused`, PR 2) | PoC 58 `run.sh` covers the redirect-free token and register calls; the endpoint and key-command rules are in ADR 0072 (own endpoint) and PR 2 tests |
| Z-INV-2 (capabilities, not ambient authority; egress limited to model routes) | Holds: the sandbox policy keeps the model routes only; MCP, admin, key and config routes are not in the sandbox policy | `internal/model/litellm/litellm.go` `Routes` (unchanged); `TestSandboxRoutesExcludeManagement` and `TestSandboxRoutesHaveNoEncodedSlashOrDotSegment` (PR 2, #537) |
| Z-INV-3 (every request attributable) | **Weaker.** A shared key per sandbox is attributed to the workspace (`key_alias`), not to the person who sent the request. The proxy's decision log keeps the key id | PoC 58: a minted key's `user_id` is the signed-in user; calls show the key, not the person |
| Z-INV-4 (no long-lived credential in agent-controlled places) | Holds. The real key is kept in zero's state (0600) and handed to the proxy path only; the sandbox holds a placeholder | ADR 0068/0105; PoC 58 keychain section for the store |
| Z-INV-5 (runtime containment) | Unchanged by this ADR | not affected |
| Z-INV-6 (revocation without the workstation's cooperation) | **Weaker.** `zero rm` deletes the key at the proxy, but the proxy does not revoke a refresh-token family on reuse (PoC 58), and the proxy keeps the key until expiry if zero cannot reach it. A remote revocation of the user's session is not in zero | PoC 58: reuse of an old refresh token does not revoke the newer one; key delete returns 200 |

## Storage of the user's token: the keychain is preferred and works from a zero-cp-like unit

Measured on a disposable VM with the user's bus and gnome-keyring as a transient
user unit (PoC 58, keychain section): storing a secret works; a transient unit
with zero-cp's hardening flags (`NoNewPrivileges`, `RestrictNamespaces`,
`RestrictAddressFamilies`, `MemoryDenyWriteExecute`, `RestrictRealtime`, ...)
reads it; a unit with a wrong bus address does not.

The boundary: any process that reaches the user's session bus can read the
secret. That is the same boundary as glab's token today (`zero auth login` keeps
the GitLab token in the keyring). A keychain entry adds no protection against the
user's own processes.

**Decided (owner approved, "like gitlab yes"):** store the LiteLLM token in the
keychain, the default, as for the GitLab token (`glab` precedent). A 0600 file under
zero's state is used only with `--insecure-storage`; there is no silent file fallback. The keychain needs a running secret service
on the user's bus; on a host without one (a headless server) the sign-in fails
with a clear message, and a 0600 file would be the only option. I have not
measured a headless host without a secret service. A headless host without a secret service
needs `--insecure-storage`; that host was not measured.

## What the MCP relay, endpoints and doctor do with an external proxy

* **MCP relay** (`internal/zero/mcprelay.go`, `mcpproxy.go`): the bundled proxy
  is the MCP host today. An external proxy serves MCP only where the owner's
  LiteLLM has MCP servers configured. The relay reads its MCP entry from the
  external proxy's key, not from a zero-written file; a workspace with no MCP
  server on the external proxy gets no tool access, and zero says so. This is a
  visible change: **tools through the bundled proxy stop when it is removed**
  unless the external proxy has the same MCP servers. PR 3 states this in the
  output of `zero up` and in the docs.
* **Endpoints** (own LiteLLMs, ADR 0072, 0101): zero keeps the per-endpoint
  approval gate, since the key still goes to a base URL. With an external proxy
  the endpoints list is a config of that proxy, not of zero; the approval gate
  stays in zero because the question (who gets the key) is still zero's.
* **Doctor** (`internal/zero/doctor.go`, `parts.go`): the compose-tool check and
  the database check go; the sign-in check (`zero auth status litellm`) and a
  reachability check of the endpoint are added. The disk check of the bundled
  containers goes.

## Unchecked (must be done before this is accepted)

* **Licence of the SSO path:** no premium gate found in the CLI/SSO login or key
  code read (PoC 58). That is not a licence review; the owner must check the
  licence terms of the deployed version.
* **Family revocation:** reuse of an old refresh token does not revoke the
  current token family in the proxy. zero must handle this: after a reuse error
  zero deletes its stored tokens and asks for sign-in again. Not implemented in
  PR 2 yet; the ADR states it as a requirement.
* **Concurrent refresh:** two concurrent refreshes with one token give one 200 and
  one 400 (PoC 58). zero serializes refresh with a lock per credential and stores
  the new refresh token before using the new access token.
* **Minimum version:** discovery, registration and authorize are confirmed on
  v1.99.0 and v1.115.0; the key calls were run on v1.115.0 only.
* **Team keys:** `max_budget` on a key needs a team; a non-admin team key was not
  tested.
* **Refresh token expiry** over time: not measured.
* **Keychain on a headless host:** not measured (see above).

## Confirmation

* PoC 58 (`pocs/58-litellm-external-login/`): the README records the runs; `run.sh`
  repeats the sign-in and the key checks against a LiteLLM the owner controls.
* PR 2 adds tests for the endpoint and key-command rules and the refusal of a
  redirect on the token call.
* Acceptance needs the owner's answer to the storage decision and the licence
  check.
