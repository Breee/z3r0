# Warden as the identity broker: evaluation (PR #509)

Tags: **[tested]** run live on the test stack; **[source]** read in Warden v0.23.0 (b02b3c73); **[docs]** from Warden's docs, not run; **[untested]** not checked.

## Recommendation

**Do not adopt Warden yet.** Use it only as a spike for GitLab on a test instance.

Reasons, from the evidence:
- The non-admin case works, but only with a PAT the user created. We could not test a real self-service sign-in: GitLab has no keyless federation for this (docs), and our user PAT was created through the admin API as a stand-in.
- Revocation is slower than the TTL. A 1 m lease stayed valid for 8 m 43 s, bound to the agent's identity-token expiry, not the spec TTL.
- Branch scope is not Warden's. Only GitLab branch protection stops a push.
- Running a team server needs PostgreSQL, an auto-unseal KMS, an OIDC operator mount and an audit device. HA failover was not tested.

Zero's direct fine-grained PAT minting from the user's glab login works today and needs no extra service. Keep it. If a broker is wanted later, the interface should be **endpoint + identity** (below), not `mint() -> token`.

## Results

- **Non-admin user, own PAT as source [tested].** A normal user (no admin rights) with their own PAT was the source. Warden minted a PAT owned by that user (user_id 35), scoped to one project with `read_project,read_repository,download_code,push_code`. Project in scope: 200 (REST) and git 200; other project: 403. Caveat: the source PAT was created by an admin API call, not self-service.
- **Sign-in once, short-lived token without any stored PAT [docs, untested].** GitLab marks keyless federation "No" in Warden's provider docs. The docs' keyless path needs a vault producer holding a root credential. Not tested.
- **Git clone and push through the gateway [tested].** Clone and push work with the role in the path: `http://<role>:<JWT>@<warden>/v1/gitlab/role/<role>/gateway/<group>/<repo>.git`. The sandbox holds only the JWT, not a GitLab token. The form without the role in the path returned 403 on this build (not debugged further). Git needs `download_code` (and `push_code` for push) on the minted PAT; `read_repository` alone gave 403 from GitLab. Out-of-scope clone: 403; out-of-scope push: refused.
- **Branch scoping [tested].** Warden does not scope branches. A push to the default branch succeeded. With a "no push" protected branch, GitLab's pre-receive hook rejected the push (exit 1); an unprotected branch push succeeded. Use GitLab protection.
- **Lease-end revocation [tested, measured].**
  - Token 287: spec TTL 1 m, minted 13:35:00. Still active at 14:43:30 (checked 8 m after mint). Revoked 13:43:43, which is the expiry the log registered (the agent's identity token expiry, set at 13:33:54). Residual validity: 8 m 43 s.
  - Token 278 (earlier, 2 m TTL): minted 13:21:59, revoked 13:25:06 (3 m 7 s). Its bound expiry was the SVID's `exp`, the same mechanism.
  - Rule from these runs: a credential's validity is bounded by the earlier of the spec TTL and the identity token's expiry, and revocation may lag that by a sweep interval. Measured residual was 3–9 m in these runs. The spec TTL alone is not a bound.
- **GitLab-side revoke [tested].** A token revoked at GitLab gave 401 on the next Warden call.
- **SPIFFE workspace identity [tested].** Real SPIRE 1.17 issued a JWT-SVID. Warden's native `auth/spiffe` admitted it (a generic `jwt` mount rejected it). In scope 200, other project 404. An expired SVID gave 401. Fresh SVID re-check: 200 / 404.
- **Storage, seal, bootstrap [tested, non-dev server].** A PebbleDB server with a static seal and a `bootstrap` block initialised itself with no root token. It came back unsealed after three restarts. A wrong seal key stayed sealed with an auth error. Bootstrap warned: no OIDC operator, no admin group, no audit device. Bootstrap requires a non-Shamir seal.
- **HA, PostgreSQL, KMS seal [docs/source, untested].** HA is PostgreSQL-only per docs and `core/ha*.go`. Not run.
- **Impersonation [tested].** Agent alone: 401. With the person's JWT and the agent token, the action shows as the person.
- **Grafana [tested].** Warden-minted service-account token: 200; revoke gives 401. A non-admin Viewer cannot create tokens (403). OSS 11.6 has no RBAC API (404). Warden needs an Admin service account, so minted tokens carry that power.
- **Kubernetes (kind) [tested].** TokenRequest-minted token: in-scope pods 200; other namespace 403; secrets 403. The broker SA needs `create serviceaccounts/token` on the agent SA.

## Interface zero should expose

Warden's shape, which zero's relay already follows, is **endpoint + identity**, not `mint() -> token`:
- The sandbox calls a local endpoint (`/mcp/<server>` in `internal/mcprelay/relay.go`, or the Warden gateway path). The token is never sent to the sandbox.
- The broker (zero's relay, or Warden) attaches the credential and enforces the method/tool allow-list. `relay.go` checks methods and drops the sandbox's auth header [source].
- Who presents the workspace JWT-SVID: the host-side caller (zero's relay or a sidecar), not the sandbox code. In our tests the caller held the SVID. Abuse check: an SVID is a bearer token for its own lifetime (300 s in our SPIRE setup). If the sandbox can read it, it can call the gateway for that scope until expiry. Not tested beyond that.
- Zero's direct mode: the same endpoint, minting through the user's glab PAT (`syncMCP` in `internal/zero/mcpproxy.go`), stored host-side at 0600.

## Project health (GitHub API, 2026-12-30)

- Created 2025-11-25; MPL-2.0; not archived; 199 stars, 11 forks, 8 open issues.
- Releases: v0.23.0 (2026-12-11), v0.22.0 (2026-11-06), v0.21.0 (2026-10-05), v0.20.0 (2026-09-12). Roughly monthly.
- Contributors: `stephnangue` 1034 commits, dependabot 54, superbiche 5, two others. Bus factor is one.
- Security advisories API: 0. Code-scanning alerts not readable with our access. That is not proof of no vulnerabilities.

## Cost of running a team server [docs]

PostgreSQL with `ha_enabled`, TLS, an auto-unseal KMS or transit seal, an OIDC operator mount, an audit device, and a Warden-admin group. Who holds the admin credential: the source PAT or OAuth app (GitLab admin token, Grafana Admin SA) is stored in Warden's config store. Anyone who can read that store can mint for any user it covers. The non-admin user-PAT source avoids that, but the user PAT is then stored instead.

## Reproduction

Commands are in the PR history of this session; the key ones:
- Dev server: `docker run -d --name <name> --network host ghcr.io/stephnangue/warden:v0.23.0 server -dev -dev-listen-address=127.0.0.1:8600`
- Source: `warden cred source create user-pat -json '{"type":"gitlab","config":{"gitlab_address":"https://gitlab.localhost","auth_method":"pat","personal_access_token":"<PAT>"}}'`
- Spec: `warden cred spec create user-scoped -json '{"source":"user-pat","config":{"mint_method":"personal_access_token","project_ids":"49","permissions":"read_project,read_repository,download_code,push_code","ttl":"1m"}}'`
- Git: `git clone "http://normal:$JWT@127.0.0.1:8600/v1/gitlab/role/normal/gateway/<ns>/<repo>.git"`

## Cleanup and side effects

- Test GitLab: projects 45–50 and users `wardentest-alice`, `eval-normal` deleted (204/202). Test PATs revoked. Verified after cleanup: 0 users, 0 projects, 0 active test PATs.
- Containers `warden-scratch` and `warden-eval` removed. Non-dev server and SPIRE test server/agent stopped; no processes of mine remain. Scratch dirs removed.
- **Side effect:** the stack's in-cluster `spire-server-0` was restarted once by a mistaken kill earlier (restart count rose to 5). When re-checked at the end, Ready is true and restartCount is **6**. I did not restart it in this final pass and did not find the cause. Someone should check it.
- No change to `warden.localhost`, the z207/z208/z209 VMs, the z3r0 checkout, or other PATs and processes.
- Not merged; #491–#494 not closed.

## Still untested

HA failover, PostgreSQL, KMS seals, keyless federation with a real IdP, self-service PAT creation by a real user, the listener→operator mode, agentgateway, branch scoping beyond GitLab protection, and the SVID-abuse path from inside a sandbox.
