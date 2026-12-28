# GitHub as a forge: research (#186)

Status: research only. No GitHub account was used and nothing was run live.
Source of the token model decision: ADR 0088.

## 1. Token types

| Token | Can be narrowed per repo | Can be narrowed per permission | Lifetime | Use for zero |
|---|---|---|---|---|
| Fine-grained PAT | yes (selected repos, one resource owner) | yes | user-chosen; org may cap it | no: cannot be created by API; tied to a human user |
| Classic PAT | no (all repos of the user) | no (scopes such as `repo`) | user-chosen | no |
| OAuth token from `gh auth login` | no | no | until revoked | no |
| GitHub App installation token | yes (`repository_ids`, up to 500) | yes (`permissions` body, subset of the app's grant) | 1 hour | **yes** |

Sources:
- Fine-grained PAT, classic PAT, limits (no API creation, outside collaborators, Packages, Checks API): https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens
- Installation token: "Installation tokens expire one hour from the time you create them"; `repository_ids` (max 500) and `permissions` narrow it; it "cannot be granted access to repositories that the installation was not granted access to" and "cannot be granted permissions that the app was not granted": https://docs.github.com/en/rest/apps/apps (section "Create an installation access token for an app", `POST /app/installations/{installation_id}/access_tokens`)
- Installation list and the account's `repository_selection` (`all` or `selected`): same page, `GET /app/installations`.
- Token format note: from 2026-04-27 new installation tokens use a stateless `ghs_` format; code must not assume a 40-character length: same page.

Consequence: only the App installation token gives per-repo and per-permission narrowing without a human's PAT. Fine-grained PATs are a fallback for a user who cannot install an app; they are not narrowed by zero.

## 2. Per-repo and per-branch limits

- Per repo: installation token `repository_ids` (above). Installation scope: "Only select repositories" at install time.
- Per branch: no token-level branch scope exists in any token type. Branch limits are enforced by **rulesets** (server side), see section 3. zero's branch rule (push only to `zero/...`) stays in zero's push gate; the server cannot know zero's naming rule unless a ruleset is set up for it.

## 3. Rulesets

- Create / update / list: `POST|PUT|GET /repos/{owner}/{repo}/rulesets`. Targets `branch`, `tag`, `push`. Conditions `ref_name.include` accepts `~DEFAULT_BRANCH` and `~ALL`. Rules include `update`, `deletion`, `non_fast_forward`, `creation`, `required_status_checks`, `pull_request`, `required_signatures`, `file_path_restriction`, `workflows`: https://docs.github.com/en/rest/repos/rules
- `bypass_actors` with `actor_type` `Integration` (the app) and `bypass_mode` `always|pull_request|exempt`. Zero's app must not be in bypass.
- Read the effective rules for a branch: `GET /repos/{owner}/{repo}/rules/branches/{branch}` (returns active rules; "evaluate" and "disabled" are not returned): https://docs.github.com/en/rest/repos/rules
- Plan limit noted in the issue comment of 2026-11-28 (not re-verified here): rulesets on private repos of personal accounts need GitHub Pro. Re-check before the live run.

## 4. API hosts

- REST: `https://api.github.com` (all `/repos`, `/app`, `/repos/{o}/{r}/rulesets`).
- GraphQL: `https://api.github.com/graphql` (one path; no path-level limit, so GraphQL cannot be allowed per repo by network policy alone; gate in zero).
- Git over HTTPS: `https://github.com/<owner>/<repo>.git`, with `x-access-token` as the username and the installation token as password (issue comment 2026-11-27; zero's `GitUser()` returns `x-access-token`).
- Git object transfer and archives: `codeload.github.com`, `objects.githubusercontent.com`; uploads: `uploads.github.com` (from the 2026-11-27 issue research; not re-fetched).
- Open point: host of Actions log downloads (not confirmed).

## 5. Capability mapping (`internal/policy` and `internal/forge/github/github.go`)

Names in `internal/policy/policy.go` `DefaultCaps`: `git.read git.commit git.push gitlab.issue.read gitlab.mr.read gitlab.pipeline.read`. Names in `internal/forge/github/github.go` `Caps`:

| zero capability | GitHub name (github.go) | App permission | Notes |
|---|---|---|---|
| git.read | git.read | `contents: read` | clone and fetch |
| git.commit | git.commit | none | local only |
| git.push | git.push | `contents: write` | server rules still apply; a push that changes `.github/workflows/` needs `workflows: write` (2026-11-27 research; the permissions page did not load here) |
| issue.read | github.issue.read | `issues: read` | |
| mr.read (GitLab merge request) | github.pr.read | `pull_requests: read` | GitHub calls them pull requests |
| mr.create | github.pr.create | `pull_requests: write` | |
| pipeline.read | github.actions.read | `actions: read` | GitHub Actions runs |
| ci.run | core.CapCIRun | none | a push starts Actions by itself; no extra permission |

Permission names: https://docs.github.com/en/rest/apps/apps (the `permissions` object in the installation schema: `actions`, `contents`, `issues`, `pull_requests`, `workflows`, `metadata` ...). `metadata: read` is needed for any call and is set by default.

Mismatch to fix in the ADR follow-up: `DefaultCaps` uses the `gitlab.*` names; a GitHub workspace must use `github.*` names. ADR 0088 decides this.

## 6. Open items (not checked, need the live run)

- Does a push by an installation token that touches `.github/workflows/` fail without `workflows: write`? (PoC 33.)
- Exact rule set on a throwaway repo: non-default branch push allowed, default branch refused.
- Rate limits for installation tokens per app: not read here.

## Sources used

1. https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens (fetched)
2. https://docs.github.com/en/rest/apps/apps (fetched; installation token section)
3. https://docs.github.com/en/rest/repos/rules (fetched)
4. Issue #186 comment 2026-11-27 (research summary, not re-fetched): https://github.com/Breee/z3r0/issues/186#issuecomment-7229214678
5. Repo: `internal/policy/policy.go`, `internal/forge/github/github.go`, `docs/spec/interfaces.md` section 6.

Not fetched: `choosing-permissions-for-a-github-app` (the fetch failed); the permission list was taken from source 2.
