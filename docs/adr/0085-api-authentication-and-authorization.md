---
status: proposed
date: 2026-12-28
deciders: bree
requirements: [Z-INV-1, Z-INV-4, Z-OS-3]
---

# 0085 — the API authenticates principals and authorizes per workspace with roles

Refines ADR 0084 (trust boundary, `bearerAuth`) and extends ADR 0075/0076 (zero touches only the tokens it minted) to the API. Supersedes nothing.

## Context

ADR 0084 declares a bearer scheme and leaves the k8s credential model open. The API will serve a web UI, the CLI, CI jobs, and workloads in the cluster. Each has a different identity source. The model must hold on Kubernetes without a rewrite, and local mode must stay simple.

Current practice that this ADR follows:

- **OAuth 2.1 (draft, consolidating RFC 6749 and its BCPs):** the authorization code grant with PKCE is required for all clients, including confidential ones. The implicit grant and the resource owner password grant are removed.
- **RFC 9068 JWT access tokens:** a resource server validates `typ: at+jwt`, `iss`, `aud`, `exp`, and `scope`. Tokens are audience-bound to this API.
- **RFC 8693 token exchange:** a workload swaps its identity token for an access token scoped to this API. Used for delegation, not for the first login.
- **RFC 9126 (PAR)** is optional for the CLI and recommended for the web BFF when the IdP supports it.
- **Kubernetes ServiceAccount tokens:** use the TokenRequest API. Tokens are short-lived, bound to an audience and to a pod, and never the long-lived secret tokens.
- **SPIFFE / SPIRE:** workloads get a JWT-SVID with the SPIFFE ID as `sub` and an explicit `aud`. The verifier checks the trust domain, not the network.
- **GitHub and GitLab OIDC for CI:** the job receives an ID token whose claims (project, ref, environment) are the identity. No stored secret is needed.
- **API keys:** store only a hash (SHA-256 of a 256-bit random value is enough for high-entropy keys), show the value once, carry scopes and an expiry, and allow rotation with an overlap window.

## Decision

### 1. Principals

| Principal | Who | How it authenticates | Token the API sees |
|---|---|---|---|
| Human (CLI) | a person at a terminal | OAuth 2.1 authorization code + PKCE (S256) against the OIDC IdP; loopback redirect `http://127.0.0.1:<port>/callback` | JWT access token (RFC 9068), `aud` = this API |
| Human (web) | a person in a browser | OIDC authorization code + PKCE, run by a backend-for-frontend (BFF). The browser gets an HttpOnly, Secure, SameSite=Strict session cookie; the BFF holds the tokens | Cookie to the BFF; the BFF calls the API with a JWT access token |
| Service account | a named non-human identity owned by a workspace owner | Client credentials grant from the IdP, or a k8s ServiceAccount token (TokenRequest, audience = this API) | JWT access token or projected SA token |
| Workload (cluster) | a pod that calls the API | Projected ServiceAccount token (bound audience, ≤ 1 h) or SPIFFE JWT-SVID; both exchanged for an API token with RFC 8693 when the audience differs | JWT access token, `sub` = SPIFFE ID or SA identity |
| Workload (CI) | a GitLab or GitHub job | OIDC ID token from the forge, exchanged at the IdP (trust rule on `project`, `ref`, `environment` claims) | JWT access token, short-lived (≤ 15 min) |
| Script | a person's automation | API key (`zk_` prefix, 256-bit random, sent in `X-Zero-Key`) | Key looked up by hash |
| Local | the person at the machine | No network credential. Unix socket (or loopback) peer credentials (`SO_PEERCRED`) map to the local owner principal | Peer identity; same RBAC check as any other principal |

Rules:

- zero does not issue its own login. The IdP is the only issuer for humans. API keys are the one thing zero mints, and it records them against a principal.
- A token for one audience is never accepted by another service. zero checks `aud` against its own identifier and rejects tokens without it.
- zero never accepts an administrator's token as its own identity (ADR 0075/0076). Cluster-admin ServiceAccounts are not mapped to a zero owner.

### 2. Tokens, audience and scope

- **Audience:** `https://zero.example.internal/api` (one identifier per deployment). Tokens for the BFF, the CLI and workloads all name it.
- **Lifetimes:** human access token 5–10 min; refresh token rotated on use, 8 h idle, 24 h absolute (IdP config). Workload tokens ≤ 15 min. API keys have an expiry (default 90 days, max 1 year).
- **Scopes** (OAuth scope strings, also carried in API key records):
  - `workspaces:read`, `workspaces:write`
  - `policy:read`, `policy:write`
  - `sandbox:read`, `sandbox:operate` (up, down; pause and resume when added)
  - `doctor:read`
  - `policy:approve` (x-draft; see 4)
  The scope list is in `components/securitySchemes/oauth2Pkce/flows/authorizationCode/scopes`.
- The IdP sets the scopes the client may ask for. zero checks the scope and then the role. A scope alone does not grant access to a workspace.
- `/health` is unauthenticated for probes (ADR 0084).

### 3. RBAC: roles per workspace

Roles are bound to a principal per workspace. A deployment-wide admin role exists only for the platform operator and cannot read workspace contents.

| Role | Can |
|---|---|
| `viewer` | read workspaces, directories, policy, sandbox status, doctor |
| `operator` | viewer, plus sandbox up, down, pause, resume; add or drop directories |
| `owner` | operator, plus rename or delete the workspace, change policy, manage role bindings and API keys of the workspace |

Rules:

- **Policy changes need `owner`.** A PUT to policy by an `operator` is 403 `forbidden`. This keeps ADR 0082's guarantee that the workspace owner, not a sandbox user, sets permissions.
- **Approvals are separate.** Approving a wider policy (x-draft) needs `policy:approve` and a principal other than the one who proposed the change. An owner cannot approve their own change. The approver is recorded in the audit log.
- **Scope and role both apply.** Missing scope → 403 `insufficient_scope` with the required scope named. Role too low → 403 `forbidden`. Unknown workspace for this principal → 404 (no existence leak).
- Role bindings are stored with the workspace (ADR 0082 model) and changed through the API only.

### 4. Revocation, rotation and the API key lifecycle

- **Human sessions:** revoke at the IdP. The BFF drops its session on logout or on refresh failure. zero checks `exp` and a short token lifetime; no per-request introspection is needed.
- **Service accounts and workloads:** revoke by removing the principal's role binding (effective immediately), or by disabling the IdP client or SA. Short token lifetimes bound the window.
- **API keys:** stored as `(id, prefix, sha256(secret), principal, scopes, created, expires, last_used, revoked)`. The secret is shown once. Rotation creates a new key, both work for an overlap window (default 24 h), then the old key is revoked. Revoking a key takes effect on the next request.
- zero revokes only what it minted (API keys). For IdP tokens and SA tokens it only stops trusting them.

### 5. Audit fields

Every authenticated request writes one audit record, without secret values:

`time`, `request_id`, `principal` (`sub` or key id), `principal_type` (`human`, `service`, `workload`, `api_key`, `local`), `auth_method` (`pkce`, `bff_session`, `client_credentials`, `sa_token`, `jwt_svid`, `ci_oidc`, `api_key`, `peer_cred`), `issuer`, `audience`, `scopes`, `workspace`, `role`, `operation_id`, `decision` (`allow` / `deny`), `reason` (stable code), `source` (client IP or peer pid, not the token). Approvals add `proposed_by` and `approved_by`.

### 6. Local mode stays simple

Locally the same RBAC runs. The socket or loopback listener takes the peer identity; zero maps it to a single local principal with `owner` on every workspace it manages. There is no login screen, no IdP and no key. The check code path is the same, so the k8s role model is tested locally too. The OpenAPI `security` list does not carry a local alternative: a local server is described by the peer-credential rule in the spec description.

### 7. What the schema declares

`docs/api/openapi.yaml` declares `oauth2Pkce` (authorization code, PKCE S256, scopes), `oidcDiscovery` (openIdConnect URL), `bearerAuth` (HTTP bearer, JWT), `apiKey` (header `X-Zero-Key`) and `sessionCookie` (BFF cookie). Every operation lists the alternatives it accepts with the required scope (`x-required-scopes`). Discovery of the IdP is the IdP's document; the schema does not define `/auth` endpoints.

## Consequences

- The CLI, the web UI, CI jobs, in-cluster workloads and scripts use one API and one RBAC model.
- Adding SPIFFE or a new forge is an IdP trust rule and a claim mapping, not an API change.
- Tokens are short-lived, audience-bound, and never logged. API keys are hashed at rest.
- The web UI needs a BFF. The browser never holds an access token.
- Owners must manage role bindings. A workspace without an owner cannot change its policy; the platform operator must assign one.

Open:

1. Is a workspace owner a single human or a group from the IdP? (Affects who can rotate keys when a person leaves.)
2. Does zero require PAR (RFC 9126) from the IdP, or accept plain PKCE only?
3. Which IdP claims map to a principal (`sub` only, or `sub` + `iss` as the key)? Matches the ADR 0084 open question 4.
