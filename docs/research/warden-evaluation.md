# Warden as the identity broker: evaluation

Status: revised after the full pass (issue #491 and #492–#494). Tags: **[tested]** run live on test services; **[source]** read in Warden v0.23.0 source (b02b3c73); **[docs]** from Warden's docs, not run; **[unverified]** not checked.

## Recommendation

Use Warden as the broker for GitLab and Kubernetes now, with the admin credential held only by Warden. Do not use it for Grafana until Grafana has per-user narrow tokens (Enterprise RBAC or a dedicated account). Keep zero's own minting working: zero should mint directly where it has the user's own login, and call a broker where one exists.

Zero's broker interface should be one call: `mint(workspace_identity, service, scope, ttl) -> token`. The caller presents a workspace identity (a SPIFFE JWT-SVID or an OIDC token); the broker returns a short token narrowed to that scope. Zero's direct minting and Warden both fit this shape, so zero can switch per service without changing the sandbox side.

## Results

- **Workspace identity (SPIFFE) [tested].** A real SPIRE 1.17 server and agent issued a JWT-SVID for `spiffe://eval.test/workspace/ws-eval`. Warden's native `auth/spiffe` mount (trust domain loaded from the SPIRE bundle) admitted it, and a group rule on `spiffe_id` and `svid=jwt` granted the role. It minted a GitLab PAT: project 48 returned 200, project 47 returned 404. A generic `jwt` mount did not work for SPIFFE tokens; use `auth/spiffe`. The SVID's own expiry was enforced (an expired SVID returned 401).
- **Storage, seal, HA [tested + source].** A non-dev server (PebbleDB, static seal, `bootstrap` block) initialised itself with no root token and was unsealed. It recovered unsealed after three restarts. A wrong seal key kept it sealed with an authentication error. The bootstrap block only auto-initialises with a non-Shamir seal. The bootstrap block warned: no OIDC operator, no admin group, no audit device. HA is PostgreSQL-only [docs, source `core/ha*.go`]; a single-user local server is PebbleDB + static seal; a team server needs PostgreSQL with `ha_enabled`, an auto-unseal seal (KMS or transit), an OIDC operator mount, and an audit device. Not tested: HA failover, PostgreSQL, KMS seals.
- **Remote control plane / listener→operator [docs, unverified].** Warden's cluster docs describe active/standby nodes and forwarding. The gitlab-listener→operator mode in zero's #491 was not tested; Warden has no equivalent listener feature in the docs we read.
- **MCP / proxy vs zero's relay and agentgateway [tested for Warden; source for zero].** Warden's gateway relays GitLab MCP (`execute_mcp_tool` must be a *user* permission) and per-tool scope was enforced by GitLab (`get_project` in scope ok, out of scope `isError`). Zero's `internal/mcprelay` checks tool allow-lists and drops the sandbox's auth header [source]. agentgateway is in zero's docs as a PoC (PoC 13) for identity/tool rules, not run here [docs]. Warden covers credential minting; zero's relay and agentgateway cover tool-call policy. They are complementary.
- **Lease-end revocation [tested].** A GitLab PAT minted with a 2m TTL was revoked by Warden at 13:25:06, about 3 minutes after minting (13:21:59). It is not revoked at the exact TTL: the expiry sweep runs later. Plan for a few minutes of residual validity.
- **Revocation on the GitLab side [tested].** A token revoked at GitLab is refused by Warden on the next call (401).
- **Impersonation [tested].** The agent alone is refused (401). With the person's JWT in `Authorization` and the agent's in `X-Warden-Agent-Token`, the issue author was the person, and the token was theirs.
- **Grafana [tested].** A Warden-minted service-account token works (200) and revoking it gives 401. A non-admin Viewer cannot create or list service-account tokens (403). OSS 11.6 has no RBAC API (404). Warden needs an Admin service account, so minted tokens inherit that power.
- **Kubernetes (kind) [tested].** A TokenRequest-minted SA token gives in-scope `pods` 200, out-of-scope namespace 403, secrets 403. The broker SA needs `create serviceaccounts/token` and `get` on the agent SA, which is broader than the agent's rights.
- **Blast radius [source + tested].** The source stores an admin credential (GitLab admin PAT, Grafana Admin SA). Anyone who can read the store or call a Warden admin path can mint for any user. Keyless federation avoids the stored secret; Warden logs a warning when a spec would store one. Keyless was not tested.

## Project health (GitHub API, 2026-12-30)

- Created 2025-11-25; MPL-2.0; not archived; 199 stars, 11 forks, 8 open issues, 1 open PR.
- Latest release v0.23.0 (2026-12-11); previous v0.22.0 (2026-11-06), v0.21.0 (2026-10-05), v0.20.0 (2026-09-12): roughly monthly.
- Commits: about 1,090 on main; 1,034 by one maintainer (`stephnangue`), 54 dependabot, a few others. Bus factor is one.
- Security history: zero published GitHub security advisories; code-scanning alerts not readable with our access. This is not proof of no vulnerabilities.
- Signed releases and SBOMs with provenance are in the commit history [source: commit `9fb8f3f1`].

## Zero broker interface (what both must satisfy)

- Input: workspace identity (SPIFFE JWT-SVID preferred; OIDC accepted), service name, scope (project/namespace/dashboard), TTL.
- Output: one token, bound to that scope and TTL, never sent to the sandbox.
- Revocation: the broker revokes on lease end; zero checks the token is still valid before reuse.
- Zero's direct mode: the same call, implemented in-process for the local single-user case.

## Cleanup

- Dev and non-dev Warden servers, the SPIRE test server and agent, and the nginx/Grafana containers are stopped and removed.
- Test GitLab: projects 45–48 and user `wardentest-alice` removed; all test PATs revoked, including the GitLab-side ones Warden minted. GitLab marked projects 45 and 46 for deletion before cleanup.
- Kubernetes test namespace deleted.
- The stack's own SPIRE server restarted once during a mistaken kill (its pod is back to 1/1 Ready). It was not otherwise changed.
- No change to `warden.localhost`, the z207/z208/z209 VMs, or the stack's Warden deployment.
