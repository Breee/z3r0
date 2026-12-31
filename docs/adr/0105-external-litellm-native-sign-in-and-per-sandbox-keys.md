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
proposed; the code is in two stacked changes (PR 2: native sign-in and per-sandbox keys; PR 3: the bundled stack removed, `/token` model grant removed). Live sandbox proof is pending and happens before merge.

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
   command for it. It goes through the same code path after it has the credential.
3. Per sandbox, zero mints a key on the host with the user's token. zero sets the
   model list itself (the proxy does not refuse an ungranted model at mint), and
   caps the duration itself (the proxy accepted a 900-day key). The key is deleted
   on `zero rm` and when a workspace loses its models.
4. The sandbox holds a placeholder or an identity grant, never the key; the key
   is put on the way to the proxy only (as today, ADR 0068, PoC 20/42).

### Z-INV table

| Invariant | Holds, weaker, or lost | Evidence |
|---|---|---|
| Z-INV-1 (agent not trusted; endpoint URL and key command not settable by repo or sandbox; https only unless allow_http; no TLS skip; no redirect carrying the key) | Holds in the code. A team `config.yaml` that names `litellm` is refused at load (`TestTeamLiteLLMRefused`), like `provider_keys` and `mcp_tokens`. **Not** settable by the repo, but the endpoint is set in the user's own `local.yaml` | PoC 58 `run.sh` covers the redirect-free token and register calls; ADR 0072 (own endpoint); `internal/workspace/litellm_team_test.go` |
| Z-INV-2 (capabilities, not ambient authority; egress limited to model routes) | Holds: the sandbox policy keeps the model routes only; MCP, admin, key and config routes are not in the sandbox policy | `internal/model/litellm/litellm.go` `Routes` (unchanged); `TestSandboxRoutesExcludeManagement` (prefixes) and `TestSandboxRoutesHaveNoEncodedSlashOrDotSegment` (no `%2f`, `..`, `//`) |
| Z-INV-3 (every request attributable) | **Weaker.** A shared key per sandbox is attributed to the workspace (`key_alias`), not to the person who sent the request. The proxy's decision log keeps the key id | PoC 58: a minted key's `user_id` is the signed-in user; calls show the key, not the person |
| Z-INV-4 (no long-lived credential in agent-controlled places) | Holds. The real key is kept in zero's state (0600) and handed to the proxy path only; the sandbox holds a placeholder | ADR 0068/0105; PoC 58 keychain section for the store |
| Z-INV-5 (runtime containment) | Unchanged by this ADR | not affected |
| Z-INV-6 (revocation without the workstation's cooperation) | **Weaker.** Keys the bundled proxy minted before this change are not known to the external proxy: they stay live until their own expiry, or until deleted by hand at the old proxy.  `zero rm` deletes the key at the proxy. If the proxy cannot be reached, `zero rm` fails and keeps the key and its record (state kept for retry, like forge and MCP), so the key stays live only until the user retries or the 7-day cap ends it. The proxy does not revoke a refresh-token family on reuse (PoC 58). A remote revocation of the user's session is not in zero | PoC 58: reuse of an old refresh token does not revoke the newer one; key delete returns 200 |

## Models: exact names, the proxy decides (2026-05 revision, PR 543)

The owner's rules for models, which replace the earlier provider-prefix rules:

* A model id is a LiteLLM model name, opaque to zero: `economy`,
  `ollama/llama3.2:3b`. zero reads no provider out of it, and keeps no list of
  providers. The proxy decides which names exist.
* `models:` is a list of exact names. zero passes them unchanged to the key
  (`/key/generate`); LiteLLM enforces the grant (checked on v1.115.0: a key for
  `economy` is refused for `ollama/llama3.2:3b`). No wildcards.
* zero refuses, at config check and again at mint, what would widen a key:
  an empty list (`models: []` at mint), `*`, and the three values LiteLLM reads
  as a grant rather than a name: `all-proxy-models`, `all-team-models`,
  `no-default-models` (`SpecialModelNames` in LiteLLM's proxy types).
* Without a `models:` key and with `litellm` set, the workspace gets every model
  the signed-in user lists at `/v1/models` (chat-mode ids, in the proxy's order),
  resolved at `zero up` into the exact list the key is minted with. The up output
  says how many models and that it is all of them. If the proxy lists none, up
  fails with a message; no key is minted.
* `models: []` is an explicit no-model setup. It is told apart from no key by the
  decoder (`Workspace.ModelsSet`).
* Without a `model:` key, opencode's own default is not used here (its offline
  list is opencode's own free models, not this proxy's). zero names the first chat
  model the proxy lists, and up prints which one.

The removed: `providers:` (the proxy is external; the list gated nothing at
runtime), `provider_keys` (nothing read the key; the endpoint key comes from the
sign-in, ADR 0105 above), the provider-prefix and wildcard expansion
(`expand.go`), and the endpoint name check against a provider list.

## Copilot without LiteLLM (unchanged path, explicit gate)

Setups without `litellm` keep the direct GitHub Copilot path (ADR 0029): the
host's Copilot token is bound into the sandbox when the host has a Copilot login.
Its gate is now explicit: `Sandbox.copilotAllowed()`, true only when `litellm` is
unset. Before this change the gate was "no models"; `providers:` never gated the
token. Nobody who did not get the token before gets it now, and a workspace with
`litellm` never gets it, whatever its models.

## Owner's rule: LiteLLM stays optional

zero works without LiteLLM. The external LiteLLM is one way to reach models; the
direct Copilot path is another. Docs must not say that LiteLLM is required.

## The model relay: the sandbox never reaches the endpoint (council decision)

A sandbox cannot reach a LiteLLM bound to loopback, and a sandbox must not get
the endpoint's URL or its CA. So the sandbox calls a zero-owned host relay, the
same shape as the MCP relay (ADR 0098, `internal/mcprelay`):

* The sandbox's opencode URL is `http://host.openshell.internal:18098/s/<gate
  key>/llm/v1`, on the MCP listener. Its egress rule names that host and port
  only (`litellm.Policy(gateHost, llmPort, ...)`), never the endpoint.
* The relay (`internal/llmrelay`, wired in `internal/zero/llmrelay.go`) forwards
  only the routes in `litellm.Routes`, with the path matched exactly (encoded
  slashes, backslashes, double slashes and dot segments are refused).
* The sandbox's own key (`models.external-key`) is the only credential. It is
  checked before any upstream call; an unknown or missing key gets 401 and the
  endpoint sees nothing. Nothing else is attached: no sign-in token, no other
  key.
* The upstream is the configured endpoint (`local.yaml`, read on the host at each
  request), with the host's trust store. No redirects are followed, no TLS
  verification is skipped, streamed (SSE) answers are copied as they arrive, a
  request or non-streamed answer is capped at 1 MiB, a call at 10 minutes.
* An upstream error body is not relayed, and the key is replaced in any answer.
  Works for remote endpoints the same way.
* The host trust store must trust the endpoint. Checked on this laptop with a
  read-only request: Go's `http.Get` to `https://litellm.localhost/health/liveliness`
  returns 200 with the mkcert CA. `litellm.localhost` resolves to loopback.
* zero-cp's unit keeps its hardening. It sets `RestrictAddressFamilies=AF_UNIX
  AF_INET AF_INET6` and no IP deny or private network, so the relay reaches
  loopback; nothing was weakened.

**What the sandbox->host hop exposes.** That hop is plain `http` on the
OpenShell gateway address, as the MCP relay's is today. A process on the host
network path between the sandbox and zero-cp could read the sandbox's key and
the prompts in that hop. The hop is not encrypted and not authenticated beyond
the gate key in the URL (which names the sandbox) and the model key. The key is
the sandbox's own, limited to its models and 7 days, and zero deletes it on
removal. The endpoint hop (zero-cp to the LiteLLM) is https with the host's
trust store.

**What this decision does not prove.** The OpenShell rule for the relay port and
the sandbox's use of the relay URL are not yet live-tested; a separate live proof
runs it. The relay's unit tests fail on each revert (key check, route check,
redirects, egress rule, model URL).

### Blocker fixes on the live proof (f7ec30b)

Live proof on a disposable test VM found two blockers. Both are fixed here.

1. **Two credential rules on one host:port.** A sandbox with both MCP and models
   failed at policy set: OpenShell rejected `mcp-relay` and the model rule on
   `host.openshell.internal:18097` (conflicting `credential_binding`). The model
   relay now has its own fixed port, `llmPort` = 18098 (`internal/core/relayports.go`,
   the one source of truth with `GatePort` 18095 and `MCPPort` 18097). The model
   listener serves only `/s/<key>/llm/...`; the MCP listener serves only
   `/s/<key>/mcp/...`. Preflight checks all three ports, doctor checks the MCP and
   the model relay (`relayProblem`), and the architecture diagram lists both.
   Tests: `TestRelayPortsAreDistinct`, `TestModelRuleIsOnTheModelPort`,
   `TestListenersServeOnlyTheirOwnPaths`, and the tie test on `llmPort`.
2. **`/mcp` reached LiteLLM's own MCP tools with the model key.** `/mcp` is
   removed from `litellm.Routes`. The model routes are now `GET /v1/models`,
   `POST /v1/chat/completions`, `/v1/responses`, `/v1/messages`,
   `/v1/messages/count_tokens` and `/v1/embeddings`: the calls a model makes. Each
   of the others is needed for a model call. Test: `TestNoMCPRouteInTheModelRoutes`.

**Key restriction on the LiteLLM side: not verified here.** The minted key is
`key_type: llm_api`, which 1.115.0 refuses on `/key/*` and `/user/*` (PoC 58). It was
not shown to refuse `/mcp` or other routes, so zero's own route list is the control.
A live check of the minted key against a LiteLLM master key was not run (no master
key is available to this session). The route removal is the fix; the LiteLLM-side
restriction is an open check for the live agent.

**MCP through the host relay still works.** An `mcp_servers` entry can point at the
external LiteLLM's MCP gateway (`https://llm.example.com/mcp/<server>`). The relay
checks the sandbox's gate key and the grant, then calls the URL with the host's
`mcp_tokens` token (`Authorization: Bearer`). The sandbox never gets the URL or the
token. `https` is accepted for any host (ADR 0101 unchanged). This is a host-side
path, separate from the model key, so it works with the `/mcp` route removed.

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

**Decided (owner approved, "like gitlab yes"):** the keychain is the default, as for
the GitLab token (`glab` precedent). A plaintext 0600 file under zero's state is
used only with `--insecure-storage`; there is no silent file fallback. A keyring
failure is an error that names `--insecure-storage`. `zero doctor` warns
(`PlaintextLogin`) when a plaintext sign-in exists. A headless host without a
secret service needs `--insecure-storage`; that host was not measured.

## What the MCP relay, endpoints and doctor do with an external proxy

* **MCP relay** (`internal/zero/mcprelay.go`, `mcpproxy.go`): the bundled proxy
  is the MCP host today. An external proxy serves MCP only where the owner's
  LiteLLM has MCP servers configured. The relay reads its MCP entry from the
  external proxy's key, not from a zero-written file; a workspace with no MCP
  server on the external proxy gets no tool access, and zero says so. This is a
  visible change: **tools through the bundled proxy stop when it is removed**
  unless the external proxy has the same MCP servers. To restore tools, add the
MCP servers on the external proxy and run `zero up` in each workspace. PR 3 states this in the
  output of `zero up` and in the docs.
* **Endpoints** (own LiteLLMs, ADR 0072, 0101): zero keeps the per-endpoint
  approval gate, since the key still goes to a base URL. With an external proxy
  the endpoints list is a config of that proxy, not of zero; the approval gate
  stays in zero because the question (who gets the key) is still zero's.
* **Removed by PR 3:** `parts.models`, the compose file, Postgres, the health loop, the disk check, the `/llm/` proxy, `ZERO_COMPOSE`, the identity grant (`/token` model route), and `models.secret` for models. Tools reached through the bundled `gitlab` MCP entry stop until the external LiteLLM has MCP servers configured; `zero up` and `zero ps` no longer name a tool path through the model service.
* **Doctor** (`internal/zero/doctor.go`, `parts.go`): the compose-tool check and
  the database check go; the sign-in check (`zero auth status litellm`) and a
  reachability check of the endpoint are added. The disk check of the bundled
  containers goes.

## Skills from the LiteLLM Skills Hub (built)

The smallest source, no new interface and no plugin:

* `zero skills pull litellm --endpoint URL` uses the sign-in that
  `zero auth login litellm --endpoint URL` stored (keyring, or `--insecure-storage`),
  through the same `LiteLLMLogin` lookup as `zero auth status` and `logout`. It lists
  the skills the user may see (`GET /skill-hub/skills`, paged by `next_offset`).
* It downloads each archive (`GET /skill-hub/skills/{name}/archive`), unpacks it
  and replaces `~/.local/state/zero/skills/litellm/` only after every skill has
  passed the checks. The folders are `<name>/SKILL.md`.
* Open, not working today: naming the pulled folder under `skills:` is refused.
  `skills:` accepts only paths inside a workspace's `directories:` (ADR 0049,
  `checkGuidancePaths`), and `~/.local/state/zero/skills/litellm/` is outside them.
  The live run in #566 shows this refusal. Choosing a fix (for example a
  pull-target inside a directory, or relaxing the rule) is a design call; tracked in #565.
* The skill content is remote input. Unpacking refuses, before it writes
  anything it cannot undo: an absolute name, `..`, a backslash, a drive letter,
  a NUL or control character, a symlink, device or hard link, a duplicate name,
  a file over 2 MiB, more than 16 MiB unpacked, more than 200 entries, an archive
  over 8 MiB, and an archive without `SKILL.md` at its root. Files are 0644 and
  folders 0755 whatever the archive says. A skill name must match
  `[A-Za-z0-9][A-Za-z0-9._-]{0,127}`.
* The sign-in is a user's credential and is never passed to the sandbox. The
  key path is not used: `llm_api` keys are refused by the hub (403, checked on
  v1.115.0). A non-admin user's sign-in is enough: the hub lists only what the
  user may see.
* Not in this change: a scheduled refresh, a second source, skills written by
  the user (upload), and a skill's own scripts. A skill is text the agent reads.

Test: `internal/guidance/litellmskills` (the hostile-archive table, the caps,
the atomic replace, the 403 path) and `TestPulledSkillIsAWorkspaceSkill`.
Live: a non-admin sign-in on a throwaway LiteLLM v1.115.0 (see the PR EXAMPLES).
Still open: the skill read inside a sandbox (opencode) and the sandbox-side
read-only check; both need a VM, which this session does not have.

## Unchecked (must be done before this is accepted)

* **Live proof (PR 543):** `zero run` and `zero up` on a VM with the external
  proxy (ollama/llama3.2:3b and the alias `economy`, explicit and default model
  lists, a no-models run), results in the PR description. A setup without
  `litellm` was started on the VM; a real Copilot token was not used, so that part
  is unproven here.

* **Licence of the SSO path:** no premium gate found in the CLI/SSO login or key
  code read (PoC 58). That is not a licence review; the owner must check the
  licence terms of the deployed version.
* **Family revocation:** reuse of an old refresh token does not revoke the
  current token family in the proxy. zero must handle this: after a reuse error
  zero re-reads the stored token and deletes it only if it is still the one
  that failed; a newer token written by another process is kept and the command
  is run again.
* **Concurrent refresh:** two concurrent refreshes with one token give one 200 and
  one 400 (PoC 58). zero serializes refresh with a process lock per endpoint and,
  for file storage, a `flock` on a file in the state dir, so the CLI and zero-cp
  do not race. The keychain path has only the process lock: a second process on
  the keychain can still see `invalid_grant`, and then sign-in is asked again
  (a limit, not a guarantee). The new refresh token is stored before the new
  access token is used.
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


## Research: the five services in each role (not decisions)

Purpose: check that the shared shape (`core.Login`, `ModelProvider`, `ToolProvider`, `SkillProvider`) does not block a service. This is research, not a decision. Each integration is evaluated on its own with `.opencode/skills/add-integration/SKILL.md` before anything is built. "unverified" marks a cell the sources read here did not settle. Sources were read on the date of this ADR.

| Service | Role | Sign-in (official source) | Headless | Narrow per-workspace credential | Fits the interface? |
|---|---|---|---|---|---|
| GitLab | MCP | OAuth with `mcp` scope via dynamic client registration, or a fine-grained PAT with the MCP tool resource and Execute ([GitLab MCP server](https://docs.gitlab.com/user/gitlab_duo/model_context_protocol/mcp_server/)). Legacy PATs, project and group tokens are rejected by the MCP endpoint | PAT | yes: fine-grained PAT (ADR 0020); PAT rotate sets expiry, default one week; revoke by ID ([PAT API](https://docs.gitlab.com/ee/api/personal_access_tokens.html)) | yes: `ToolProvider` plus `core.Login`. Read-only via header `X-Gitlab-Mcp-Server-Read-Only` (service-side) |
| GitLab | models, skills | not checked here (models: GitLab Duo; skills: unverified) | — | — | unverified |
| GitHub | MCP | remote server: OAuth (browser) or a PAT as Bearer; local server: `GITHUB_PERSONAL_ACCESS_TOKEN`, OAuth fallback with device code ([GitHub MCP server README](https://github.com/github/github-mcp-server/blob/main/README.md)) | PAT or device flow | PAT: no per-workspace mint in the docs read; OAuth user token has the user's rights and the app's (earlier source: 8 h, refresh 6 months). Read-only via `--read-only`, toolsets via `--toolsets` | yes for `ToolProvider` (read-only and toolsets are config); the mint is unverified |
| GitHub | models, skills | not applicable (models: unverified). Skills: the server's "MCP Skills" bundle is a server feature, not a skill source for zero | — | — | unverified |
| Grafana | MCP | service-account token in `GRAFANA_SERVICE_ACCOUNT_TOKEN` ([mcp-grafana README](https://github.com/grafana/mcp-grafana/blob/main/README.md)); creating one needs an admin-side role (earlier source) | token | service account per workspace: unverified in this run. `--disable-write`, `--enabled-tools`, and label enforcement (`--prometheus-enforced-matchers`, `--loki-enforced-matchers`) narrow it | yes for `ToolProvider`; the per-workspace mint is unverified |
| Grafana | models, skills | not applicable | — | — | unverified |
| Kubernetes | MCP | none of its own: the server reads a kubeconfig. Guardrails are best-effort; RBAC on the identity is the control ([kubernetes-mcp-server README](https://github.com/containers/kubernetes-mcp-server/blob/main/README.md)). OAuth/OIDC only in HTTP mode | kubeconfig | the mint is the cluster identity and RBAC: a per-workspace ServiceAccount token is unverified in this run | yes for `ToolProvider`; the `core.Login` step is a kubeconfig context (ADR 0099), not a web sign-in |
| Kubernetes | models, skills | not applicable | — | — | unverified |
| LiteLLM | models | PKCE, discovery, refresh rotation, revoke ([CLI sign-in](https://docs.litellm.ai/docs/proxy/cli_sso); PoC 58 on v1.115.0) | token file (this ADR) | yes: `/key/generate` as a non-admin, models and duration set by zero (PoC 58) | yes: `core.Login` and `ModelProvider` |
| LiteLLM | MCP | MCP gateway with access by key and team ([LiteLLM MCP](https://docs.litellm.ai/docs/mcp)) | token file | key scoped to MCP routes: the sign-in grant has `litellm:mcp` scope for MCP-only credentials (same CLI sign-in page) | yes: `ToolProvider` |
| LiteLLM | skills | Skills Hub: `GET /skill-hub/skills` and `GET /skill-hub/skills/{name}/archive` (v1.115.0, read in the image's source; [LiteLLM skills](https://docs.litellm.ai/docs/skills_gateway)) | the user's sign-in (`llm_api` keys get 403 on the hub) | yes: the user's own grant decides what is listed; the archive is a ZIP with `SKILL.md` at its root | yes: a host folder through `SkillProvider` (see Skills below) |

What the research says about the shape:

1. **One sign-in, several roles.** LiteLLM has models and MCP (and maybe skills) on one login. `core.Login` is per service and shared by the role providers, so one `zero auth login litellm` serves `ModelProvider` and `ToolProvider`. This fits. The providers must share the login object, not each sign in.
2. **`ToolProvider.Grant(ws)` has no scope.** Read-only and toolset limits are service-side in every MCP server above, so they are config keys, not interface arguments. Left as is until an integration needs a per-grant scope; no speculative field added.
3. **Skills (decided, existing pattern).** `core.SkillProvider` stays unchanged. A LiteLLM skill source fetches on the host with the sign-in, writes into a host directory, and returns that directory through `Skills(refs)`. It is not a `ToolProvider`: a skill is a directory of files the agent reads, not a server the agent calls. The format and the fetch are built later, after the deep dive on the real instance shows what `/skills` returns in v1.115.0.
4. **Nothing blocks the Login shape.** The shapes that did not fit are a kubeconfig context (no web sign-in) and a pasted token (the token-file path). Both are inputs to `core.Login`, not new methods.

Open items (not decided here):

- Per-workspace mint for GitHub, Grafana and Kubernetes: unverified in this run; each gets its own PoC before its ADR.
- LiteLLM skill source: decided and built, see "Skills from the LiteLLM Skills Hub" below.

## Key type and sandbox routes (finding, LiteLLM 1.115.0)

- A non-admin key with one model could call `/key/generate` (a new key with a model it did not have) and `/key/list` (hashes of all keys). Auth passed on use. Reproduced on the stand-in.
- Fix at mint: `key_type: "llm_api"` on `/key/generate`. Live on a disposable test VM: the minted key gets 403 on `POST /key/generate`, `GET /key/list`, `GET /user/list`, and 200 on `GET /v1/models` and `GET /v1/skills?custom_llm_provider=litellm_proxy`. `allowed_routes` is not sent (a non-admin gets 403).
- Fix in the sandbox: the egress allow-list `litellm.Routes` holds only `/v1/models`, the LLM calls and `/mcp`; a test pins that no management route is in it.
- Skills: a database-backed skill needs `custom_llm_provider=litellm_proxy`; no Anthropic key is needed.
