---
status: proposed
date: 2026-12-31
deciders: Julian Wachter (owner)
requirements: [Z-INV-1, Z-INV-2, Z-INV-3, Z-INV-4, Z-INV-5, Z-INV-6]
---

# 0108. Model providers: all connected providers per workspace, direct where the endpoint allows it, the relay otherwise

Refers to #547 (direct providers), ADR 0029, 0068, 0084, 0098, 0104, 0105.

## Context and Problem Statement

zero reaches models through LiteLLM (ADR 0105) and GitHub Copilot (ADR 0029). #547 adds more providers. The owner decided that a workspace can use **all providers connected to zero**, in any combination (for example Copilot together with LiteLLM), and that no provider is excluded. Only Copilot and LiteLLM are built now.

## Decision Drivers

* Z-INV-4: the real key never enters the sandbox.
* Z-INV-2: egress only to the endpoints of the providers a workspace uses.
* Z-INV-6: revoking a workspace's access works without the sandbox's cooperation.
* One sign-in and one config shape for every provider, following opencode.

## Considered Options

* **A. Relay for every provider.** Simple, one path. Rejected: it makes zero forward traffic that OpenShell can carry itself.
* **B. Direct for remote endpoints with public certificates; the relay for local, loopback and private-CA endpoints.** Chosen.

## Decision Outcome

Chosen: **B.** zero passes opencode's `providers` block through unchanged. OpenShell holds the credentials. A remote endpoint with a public certificate is reached directly. A local, loopback or private-CA endpoint goes through the model relay. `litellm.localhost` keeps working unchanged through the relay.

### Configuration

* zero passes opencode's `providers` block through unchanged. It holds only opencode fields. zero adds no `kind` and no nesting.
* zero's own setting, separate from that block, maps each provider ID to the OpenShell provider that backs it: `providers.<id>.backend: litellm | copilot`. The mapping is the smallest that works: one backend name per provider ID. The workspace lists the provider IDs it uses. A workspace that lists nothing gets all providers connected to zero and all their models; listing providers or models narrows it. The user never names an OpenShell provider.
* Model names are `provider/model`, as opencode does. The workspace's `models` is the allow list per provider; `provider/*` allows all of that provider's models.
* Breaking change to `zero config`, no compatibility (AGENTS.md).

### Sign-in: `zero auth login <service>`

* One command per service, extending the existing `core.Login` per service (ADR 0105, 0104). `zero auth status` and `zero auth logout` stay as they are.
* `zero auth login github` is the Copilot sign-in. The GitHub forge (later) uses the same command with its own token. The Copilot token must not get repository access, so the forge token is a separate sign-in.
* `zero auth login litellm` is the LiteLLM sign-in (ADR 0105).
* Login stores the host-side credential and creates or updates the OpenShell provider itself. The user never names an OpenShell provider.
* Reuse opencode's sign-in where it exists: `opencode auth export` is already used for Copilot. Unverified: whether other providers' stored credentials can be exported the same way.

### Two paths

1. **Direct (remote endpoint, public certificate).** The sandbox calls the provider's base URL. OpenShell does the credential work: the sandbox holds a placeholder, and the gateway swaps in the real value only for requests to the endpoint declared by the provider profile (endpoint-bound static credentials, OpenShell v0.1.12 docs, not verified by a PoC). Signing (SigV4) and OAuth refresh are documented there too; no provider in this ADR uses them.
2. **Relay (local, loopback or private-CA endpoint).** The sandbox calls `http://host.openshell.internal:<port>/s/<gate key>/<provider-id>/...` on the relay. The relay holds the real key and forwards only the routes of that provider, for that workspace.
   * Relay rules: the gate key identifies the workspace; a route allowlist per provider (host, method, path with the query stripped; management paths in no list); sandbox headers dropped except the provider's version header; the model is read from the body and checked against the grant (403 before upstream); no redirects; logs never carry a key.
   * Per-sandbox key minting stays where the provider supports it (LiteLLM `/key/generate`, ADR 0105). The minted key is held by the relay, not the sandbox.

### Copilot host-token exception (owner accepted)

The owner accepted this exception for workspaces that use Copilot:

* The host's GitHub OAuth token (from `opencode auth`, no expiry) is held by the OpenShell gateway as the `copilot` provider credential (`expires: 0`, placeholder in the sandbox, swapped on requests to `api.githubcopilot.com`).
* Any process running as the opencode binary in the sandbox can use it (binary match, not identity). The token is not narrowed to the workspace.
* Revoke = unbind from the workspace. It does not revoke the token at GitHub; that needs `opencode auth logout` on the host.
* This is the one exception to Z-INV-4 in this ADR. It is the same as ADR 0029. By default every workspace gets the Copilot host token once Copilot is signed in, because every workspace has all connected providers by default. `zero doctor` lists it.

### Revoke

* `zero rm <ws>`: the relay refuses the gate key first, then each provider's key or grant is removed. Fail closed: if a provider cannot be reached, `zero rm` keeps the workspace record and names the provider.
* Removing a provider's sign-in revokes its keys for every workspace that used it; other providers keep working.

### Invariants

| Invariant | Design | Check |
|---|---|---|
| Z-INV-1 agent not trusted | Relay checks gate key, route, path and model; direct path reaches only endpoints in the provider profile | Relay tests: unknown key, ungranted model, unlisted path → refused |
| Z-INV-2 capabilities, not ambient authority | Egress goes to the providers the workspace has (by default all connected) + relay address; per-provider allowlist | Egress test per provider |
| Z-INV-3 authenticated, attributable | Gate key identifies the workspace; logs carry workspace, provider, model, status | Log test: no key value |
| Z-INV-4 no long-lived credential in reach | Real keys on the host or in the gateway; sandbox holds placeholders and the gate key. **Exception:** Copilot host token (above) | Test: sandbox env, config, policy and files contain no real key |
| Z-INV-5 runtime containment | Unchanged | Existing sandbox conformance tests |
| Z-INV-6 revocation is authorization | Gate key first, then provider keys; fail closed | Tests: unreachable provider keeps the record; gate key refused after `zero rm` |

### OpenShell version

zero requires OpenShell >= 0.1.12 (`scripts/phase1-check.sh`). Provider profiles and endpoint-bound static credentials are in the v0.1.12 docs. Not verified by a PoC.

## Proof of concept

* PoC 60 (`pocs/60-multi-provider-config`): opencode sends two providers' requests to their own base URLs with their own auth headers, in one config. Stand-in endpoints only.
* Direct path: no PoC yet. Required before it ships: a placeholder swapped at a profile endpoint and refused at any other host.

## Implementation order (small PRs under #547)

1. **This ADR + PoC 60.** Owner accepts the decisions.
2. **Config.** `providers` pass-through and `providers.<id>.backend`; `zero config` validation.
3. **Sign-in.** `zero auth login <service>` creates or updates the OpenShell provider; `auth status`/`logout` consistent.
4. **Relay.** Per-provider routes, gate key, allowlists, model check, key swap, streaming; LiteLLM moves here with no behaviour change.
5. **Direct path** for Copilot or one remote endpoint, with its PoC.

Further providers: one sentence, each in its own PR with its own PoC, after the above.

## Consequences

* One config shape, one sign-in command, one set of rules for every provider.
* Copilot's exception stays and is listed in `zero doctor`.
* Breaking change to `zero config`.
