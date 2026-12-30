# PoC 58: an external LiteLLM with native PKCE sign-in and per-sandbox keys (ADR 0105)

Proves the three things ADR 0105 depends on, against a stand-in LiteLLM
v1.115.0 (the owner's endpoint version) run in a disposable VM, not on a laptop:

1. Native PKCE sign-in as a **non-admin** user works end to end (discovery,
   registration, sign-in, consent, code, token exchange with `resource`).
2. A non-admin session may mint and delete its own keys (`/key/generate`,
   `/key/delete`), and what it can and cannot set.
3. zero's own limits are needed: a minted key is **not** limited to the user's
   model grant at mint time, and refresh tokens rotate but reuse does not revoke
   the family.

Run: `pocs/58-litellm-external-login/run.sh <base-url>` against a LiteLLM you
control. It needs a non-admin user created with the admin key and an invitation
(see the flow below). No key is printed; the master key is read from
`LITELLM_MASTER_KEY`.

## Setup used for the recorded results

- LiteLLM `docker.io/litellm/litellm:v1.115.0` and `postgres:16-alpine`, rootless
  podman 4.9.3 in an Ubuntu 24.04 VM, `EXPERIMENTAL_UI_LOGIN=True`.
- Two existing models on the proxy: `fake-model` (granted to the user) and
  `fake-model-b` (exists, not granted). Upstream is a local mock that answers
  OpenAI-style chat with fixed token counts.
- A per-model price in `model_info` so spend accrues.

## Sign-in flow (what the PoC does, in order)

1. `GET /.well-known/litellm-cli-auth` → `contract_version` 1, issuer equal to the
   base URL, `S256`. The answer also has `dpop_signing_alg_values_supported`,
   which the docs do not list; zero ignores it.
2. `POST /register` (public client, loopback redirect, `token_endpoint_auth_method`
   `none`) → 201.
3. `GET /authorize` with PKCE and `resource` → 303 to `/sso/key/generate`, then to
   `/ui/login`.
4. `POST /login` with the **email** and password (the lookup is by email, not id)
   → 303 back to `/authorize`.
5. `POST /authorize/complete` with `decision=approve` and the page's `flow` value →
   303 to the loopback redirect with `code` and `state`.
6. `POST /token` (`authorization_code`, `code_verifier`, `resource`) → 200 with
   `access_token`, `refresh_token`, `user_role`.

A new non-admin user needs an invitation: `POST /invitation/new`, then
`GET /onboarding/get_token?invite_link=<id>`, then `POST /onboarding/claim_token`
with the onboarding JWT as the raw `Authorization` header (the JWT is the `key`
inside the returned session object's `token`). A bare `user/update` password does
not set a usable password.

## Results (recorded on the stand-in)

| Check | Result |
|---|---|
| Discovery, register, authorize, consent, token | pass |
| Non-admin `/key/generate` with `models` and `duration` | 200; `user_id` is the user; no team |
| `max_budget` without a team | 400 (refused for CLI session tokens) |
| `allowed_routes` by a non-admin | 403 (admins only) |
| `user_id` of another user | 403 |
| Delete another user's key | 403 |
| Delete own key | 200 |
| Key for `fake-model-b` (exists, not granted), call `fake-model-b` | 403 |
| Key for `fake-model`, call `fake-model-b` | 403 |
| Empty `models` key, call `fake-model-b` | 403 (`fake-model` only, the grant) |
| Mint for an ungranted but existing model | 200 at mint; the call is refused. **zero must set the model list** |
| Mint with no `models` | 200 with `models: []` |
| `duration: 900d` | 200; expiry three years out. **zero must cap duration** |
| `rpm_limit: 1` second call | 429 (enforced) |
| `tpm_limit`, `max_parallel_requests` | accepted (200), not exercised |
| User budget set low, minted key call | 422 `ExceededBudget` (user budget applies to minted keys) |
| Grant revoked from user, key minted earlier | refused (403) |
| Refresh: first refresh | 200, new refresh token |
| Refresh: reuse of the old refresh token | 400 `invalid_grant: already used` |
| Refresh: two concurrent refreshes with the same token | one 200, one 400 |
| Refresh: reuse of the old token does **not** revoke the newer token | 200. **No family revocation in the proxy** |

## Keychain from a zero-cp-like unit (ADR 0105)

Run on the VM's real user bus, with the gnome-keyring secret service started as
a transient user unit:

| Check | Result |
|---|---|
| Store a secret on the user bus | rc 0 |
| Transient unit with zero-cp's hardening (`NoNewPrivileges`, `RestrictNamespaces`, `RestrictAddressFamilies`, `MemoryDenyWriteExecute`, ...) reads it | rc 0, value matches |
| Transient unit with a bus address that does not exist | rc 1, no value |
| Transient unit with `RestrictAddressFamilies=none` | no output; not a usable negative (not interpreted) |

The boundary this shows: any process that can reach the user's session bus can
read the secret. That is the same boundary glab's token has today. A
per-service keychain entry does not add a boundary against the user's own
processes.

## Not checked here (see ADR 0105)

- The licence of the SSO path: no premium gate found in the CLI/SSO login or key
  code read; not a licence review.
- The minimum version of the full key path: discovery, register and authorize are
  confirmed on 1.99.0; the key calls were only run on 1.115.0.
- Refresh token expiry over time.
- Whether a minted key can be given a budget of its own on a team key (the proxy
  refuses it outside a team; team keys were not tested).

## Cleanup

The stand-in is disposable. The VM is halted after the run; the stand-in
containers exit with it.
