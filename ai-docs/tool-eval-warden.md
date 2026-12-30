# Tool eval: Warden (#133)

Question: can zero use Warden as its access broker (GitLab API, git over HTTPS, Kubernetes, LLM APIs, OpenBao, MCP)? Issue: #133. Source: https://github.com/stephnangue/warden, https://wardengateway.com. Updated 2026-12-30 (PR #509). The first look (2026-11-23) was docs only.

Tags: **[run]** run by the PR #509 author on Warden v0.23.0, not re-run here. **[src]** read at tag v0.23.0 (`b27ed9ae`) on 2026-12-30. **[main]** on `main` only, not in a release. **[docs]** Warden docs, not run. **[maint]** maintainer comment on #133, not verified.

## Verdict

**Do not adopt yet. Wait for the Warden release that contains git branch rules, then retest the push path. Keep zero's push gate.**

- Branch rules (#1127) are on `main` since 2026-12-29 (#1215, #1216, #1217, #1220) and are not in v0.23.0 [src]. Nothing about them has been run here.
- Warden does not check which files a push changes, does not detect force pushes, and does not cover branch creation through REST or GraphQL [maint]. zero's gate covers those cases today (see below), so the gate stays.
- Non-admin access works, but only with a PAT created through the admin API. No real self-service sign-in was tested [run].

zero's direct PAT minting through the user's glab login works today and needs no extra service. Keep it. If a broker is wanted later, the interface should be endpoint + identity, not `mint() -> token`.

## Fit

| zero need | Warden | Fit |
|---|---|---|
| Sandbox identity by JWT-SVID | `spiffe` auth, verified against a bundle; SPIRE 1.17 SVID admitted, wrong audience 401, expired 401 [run] | yes |
| GitLab API, least privilege per workspace | mints a project or group access token per role; project in scope 200, other project 403/404, revoke at GitLab gives 401 [run] | yes, classic tokens tested |
| GitLab fine-grained tokens | `gitlab_granular_token.go` exists in v0.23.0 [src]; GitLab 19.2+ with a `pat` source [maint]. Not tested here | to test |
| git clone and push over HTTPS | works with role in the URL; clone and push 200 with `download_code` and `push_code` [run]. Branch scope: not in v0.23.0 [src] | not yet; wait for the release |
| Kubernetes API per session | TokenRequest token; in-scope pods 200, other namespace 403 [run, kind] | partly |
| LLM key kept out of the sandbox | Anthropic, OpenAI, Mistral, Cohere; model allow list by a body condition [docs]. Not run | to test |
| OpenBao as secret store | credential source and backend [docs] | to test |
| Audit per call | JSON lines with identity, decision, matched rule; denial entries show the role, not the workload JWT [run] | yes |
| Revocation at the next request | suspending an agent or deleting a role applies at the next call; role deleted: 200 before, 403 after [run, partly] | partly |
| Acting for a named person | second principal, impersonation: the action shows as the person [run] | yes |
| git over SSH, container registries, human approval | none [docs] | no |

Policy sees method, path and JSON body fields, not headers, query string or git pack content [docs].

## Run results (PR #509, v0.23.0) [run]

- Non-admin user with own PAT as source: Warden minted a PAT owned by that user, scoped to one project. In scope 200; other project 403. The source PAT was created by an admin API call, not self-service.
- Git through the gateway: clone and push work with the sandbox holding only the JWT. Out-of-scope clone 403; out-of-scope push refused. Without the role in the path: 403 on this build, not debugged.
- Branch scope: a push to the default branch succeeded. With GitLab's "no push" protection, GitLab's pre-receive hook refused it. Warden did not decide.
- Storage and seal: a non-dev server with a static seal and a `bootstrap` block initialised with no root token and came back unsealed after three restarts. Bootstrap warns: no OIDC operator, no admin group, no audit device. Bootstrap needs a non-Shamir seal.
- Grafana: a Warden-minted service-account token gave 200; revoke gave 401. A non-admin Viewer could not create tokens. Warden needs an Admin service account, so minted tokens carry that power.
- Not tested: HA, PostgreSQL, KMS seal, keyless federation with a real IdP, the SVID-abuse path from inside a sandbox, agentgateway, OpenCode streaming.

### Lease timing: not yet measured

The PR reported a 1 m spec TTL token still valid 8 m 43 s after mint, and said this was bound to the agent's identity-token expiry. Its timestamps do not agree: minted 13:35:00, "still active at 14:43:30 (checked 8 m after mint)", and an identity expiry of 13:33:54, which is before the mint. **Do not cite the 8 m 43 s number until it is re-measured from the logs.** See "Corrections" below for what the code says.

## Corrections to the first run write-up

- **Images.** Only tags `v*` publish images: `release.yml` runs on tags [src]. `main` CI pushes nothing to ghcr [src]. The image-watch workflow only watches [src].
- **Branch rules are not in v0.23.0.** `b02b3c73` is the `origin/main` head, not v0.23.0. v0.23.0 is `b27ed9ae` (tag 2026-12-11). `git grep` for `ref.short`, `push.refs`, `push_options` in v0.23.0 `*.go`: 0 files [src]. On `main`: 6 files [src]. The rules were not tested.
- **TTL is not shown to be a bug.** GitLab tokens expire by date. `tokenExpiry` rounds the expiry up to the end of a UTC day, capped at 365 days (`credential/drivers/gitlab_driver.go:40, 401-415`) [src]. The granular driver's comment says the lifetime is "up to a day longer than m.ttl" (`gitlab_granular_token.go:197`) [src]. The `ttl` field "sets the expiry date and the lease TTL" [docs, `credential-drivers/gitlab.md:195`]. So a 1 m spec TTL gives a token to the end of the day, not one minute. The spec `max_ttl` caps credentials [docs, `upgrade/from-v0-21.md:593`]. It was never tested.
- **Fine-grained tokens exist.** The v0.23.0 tag has the granular driver [src]. The first write-up said they were not found in the docs. That was true of the docs we read, not of the code.
- **Storage.** The v0.23.0 code has a `pebbledb` backend (12 Go files) [src]. The storage docs list only `postgres` and `inmem` [docs]. The PR's non-dev run with a static seal used it [run]. Postgres is needed for HA [docs, maint].
- **Supply chain.** v0.23.0 `release.yml` signs with cosign and makes an SBOM with syft [src]. v0.22.0 has neither [src]. `SECURITY.md` has a reporting policy in v0.23.0 [src]. Still one maintainer [src: most commits].

## Gaps for zero (maintainer, 2026-12-29, #133)

- No check of changed files. Warden cannot catch an altered `.gitlab-ci.yml`.
- No force-push detection.
- Branch creation through REST and GraphQL is not under the git rules (#1127 out of scope).

## zero's push gate today

Facts from the code on `main` (`2defdd9`), not from the docs:

- Refs: only `refs/heads/zero/<topic>` may be pushed; no deletes; a branch that already exists is updated only by the workspace that created it (`internal/gate/wire.go` `CheckRefs`, `internal/zero/branches.go`; ADR 0085).
- Files: only with `ci.run`. The gate pushes the pack to a temporary branch with `ci.skip`, asks the GitLab compare API for the changed files against the default branch's merge base, and skips the pipeline if a file is CI config, under `.gitlab/`, or any `.yml`/`.yaml` (`internal/zero/gate.go:345-370, 443-471`; `internal/forge/gitlab/gitlab.go:515-585` (`MaxCompareFiles` 515, `DefinitionChanged` 520, `DefinitionFile` 576); ADR 0045). It does not refuse the push. A comparison of 300 files or more, a timeout, or an unknown forge result also skips the pipeline. GitHub's `DefinitionChanged` is not built (`internal/forge/github/github.go:147`).
- Without `ci.run`: the gate adds `ci.skip` and does not look at files (`gate.go:345`).
- Force pushes: not checked. The gate has no ancestry check; ADR 0030 says so.

## Misfits for zero (updated)

- Postgres only for HA; single node runs on pebble, not documented [docs, src].
- Roles and policies through API/CLI; a Terraform provider v0.1.0 exists (needs Warden v0.23) [maint, not verified].
- No external authorization hook. zero-cp would not be the place that decides.
- Upstream limits: batched list calls denied; no CRL/OCSP for X.509 SVIDs; argument conditions not evaluated when the tool list is filtered [docs].

## Collaboration

Upstream asks: git branch rules in a release (in progress, #1127); a changed-files check and a force-push check, which may fit a read-only precondition hook (#1160, the `precondition` sketch, not built). Drafts go to `ai-docs/upstream/` when they are written; none yet.
