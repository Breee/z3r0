# Warden POC (W1 to W5, #361-#365): partial results

Status: PARTIAL. Only the source checks and one live health/auth-surface check ran.
No SPIRE JWT-SVID login, no GitLab token mint, no lifecycle/audit run, no local
systemd unit run. Those checks are NOT done and are NOT claimed here.

## Versions and SHAs
- zero: Breee/z3r0 main b262f866af33a021221f899c267a954375f0a8fa (clone 2026-12-30)
- Warden: stephnangue/warden tag v0.23.0 -> commit b27ed9ae927fd844fd8d8a05d4fc74554baa7e8c
  (note: the tag object is annotated; `git clone --branch v0.23.0` warns, commit is the same)
- Live Warden: image ghcr.io/stephnangue/warden:v0.23.0 in kind-stack, `warden-0`, health reports version 0.23.0, unsealed
- Live SPIRE server: ghcr.io/spiffe/spire-server:1.16.1 (`spire-server --version` = 1.16.1), kind-stack ns `spire`

## Upstream facts (checked)
- Releases: v0.23.0 Latest 2026-12-11; v0.23.0-rc.1 2026-12-10; v0.22.0 2026-11-06; v0.21.0 2026-10-05; v0.20.0 2026-09-12 (`gh release list`, 4 in ~90 days, ~monthly).
- Licence: MPL-2.0 (`gh api repos/stephnangue/warden`). zero is MIT. MPL-2.0 is file-level copyleft: compatible for use as a separate binary, but modifications to Warden files must stay MPL.
- Security: SECURITY.md present, private reporting via GitHub advisories (verified).
- Commits: last 100 commits, 92 by Stephane Nangue, 4 Michel Tomas, 1 Julian Wachter, 3 dependabot. Single-maintainer risk. Date window of the 100 commits: all in 2026-12 (so the 90-day count is 100 with this page; not a full history count).
- Stars: 199.

## Source checks (v0.23.0)
- SPIFFE auth method exists: `auth/method/spiffe/` with `login` (`path_login.go:15`) and `config` (`path_config.go:39`). JWT-SVID needs `bound_audiences` (`path_config.go:57-80`); audience check in `auth/spiffe/verify.go:45-52`.
- Login path is `auth/<mount>/login` with field `jwt`. Mount path is not known yet (`auth/spiffe/login` returns 404 "no handler", so the mount is elsewhere on the live cluster).
- Audit: `audit/format_json_encode.go` writes `decision`, and `RoleDeniedReason`. Exact audit line for a SPIFFE deny NOT verified live.
- GitLab provider: `provider/gitlab/` is a gateway with path/escaping rewrites; no branch/tag rule engine in v0.23.0 (grep for `push_options`, `ci.variable`, `merge_request.create`, `denied`, `ref.short`, `push.refs` in .go files: 0 hits).
- githttp: `provider/sdk/githttp/githttp.go:43-48` only recognises smart-HTTP suffixes (`git-receive-pack` etc.). No ref-level or changed-file check in v0.23.0.
- Changed-file check: no `changed_files`/`diff-tree` hits in Warden Go code.
- MCP: `provider/mcp/provider.go` is a bearer-injecting httpproxy provider (Authorization: Bearer from minted credential). It can front an MCP server; it does not mint per-tool grants.

## Live (kind-stack, read-only)
- `GET /v1/sys/health` on the Warden API (via port-forward svc/warden 8400): 200, initialized, unsealed, version 0.23.0.
- `POST /v1/auth/spiffe/login` -> 404 `no handler for path` (no such mount at that path). Mount name unknown.
- `POST /v1/sys/auth`, `/v1/sys/mounts/auth`, `/v1/auth/spiffe/config` -> 403 `permission denied` (no token used; not a root login).
- Live SVID login: NOT RUN. Reason: no SPIRE entry/agent set up for a sandbox identity; out of time in this session.

## Decision per check (this partial run)
- W1 #361 source/desk checks: partly done (releases, licence, SECURITY, commits, source greps). Table per upstream (warden-central.md) NOT written.
- W2 #362 live SVID login: NOT RUN.
- W3 #363 isolation/GitLab tokens: NOT RUN.
- W4 #364 lifecycle/audit: NOT RUN.
- W5 #365 local unit/resources: NOT RUN.

## Branch rules (Breee comment 8196206819)
- The comment's branch/tag/push-option rules are on Warden `main`, not in v0.23.0: 0 hits in v0.23.0 source (see above). Consistent with the comment ("will ship in the next release").
- Warden does not look at changed files (quoted from the comment; source grep consistent). zero's push gate (ADR 0030, `DefinitionChanged` in internal/zero) stays. KNOWN DECISION, not re-tested.

## Live run (2026-12-30, lab on the host, not the shared Warden)
Setup, all loopback, unprivileged, under /tmp/w441/lab (HOME overridden):
- Warden v0.23.0 `warden server -dev` on 127.0.0.1:18400 (warden version 0.23.0). Dev mode, in-memory storage.
- SPIRE server and agent 1.17.0 (local binaries; the pinned 1.16.1 stack server was not used). Trust domain openshell.local, join_token attestation, unix workload attestor.
- Entry: spiffe://openshell.local/zero/ws/ws-a/sb/sb-1, selector unix:uid:1000, jwtSVIDTTL 300.
- The shared Warden and the shared SPIRE were not touched. Both lab processes were stopped afterwards.

### W2 (#362) SVID login, local: PASS for the checks run
- `auth/spiffe` mount: trust-domain bundle from `spire-server bundle show`; config bound_audiences=warden-lab.
- Correct audience (warden-lab): verified by the mount (the login reached the transparent-auth guard, HTTP 400 "explicit login is not supported for transparent auth methods"). Explicit login is refused by design; the SVID is used on gateway requests.
- Wrong audience (other-aud): HTTP 401 "authentication failed". Server log: `expected audience in ["warden-lab"] (audience=["other-aud"])`. Audit: response 401 on auth/spiffe/login.
- Expired SVID (5 min TTL, used ~6 min later) on a gateway request: refused, server log "token already expired". This is W2 check 6 (expiry).
- Gateway with no credential: 401, "requires an X.509-SVID or a JWT-SVID bearer token".
- NOT RUN: X.509-SVID mTLS variant (check 3, reason: not set up in the lab); team variant at spire.localhost (check 4-5, reason: not run in this session).

### W3 (#363) GitLab isolation: PARTIAL
- Setup: gitlab provider mount, auto_auth_path=auth/spiffe/, role ws-a bound to spec (mint_method=personal_access_token, permissions=read_project, project_ids=34), group ws-a-grp (rule spiffe_id=spiffe://openshell.local/zero/ws/ws-a/sb/*), policy allowing gitlab/role/ws-a/gateway/api/v4/projects/34.
- Check 1 cross-workspace refusal: project 35 via ws-a role -> 403 "permission denied". PASS.
- Check 2 positive control: project 34 via ws-a role -> 200 with the project JSON. PASS.
- Wrong audience on gateway -> 401. PASS.
- Check 3 distinct tokens / Check 4 owner and scopes: NOT RUN (reason: no ws-b role/SVID created; only one workspace was set up).
- Check 5 new workspace without config edit: NOT RUN (reason: time; the mechanism is the same role+group API used for ws-a).
- Check 6 wildcard sub pattern: NOT RUN (reason: see above).
- Finding: mint_method=personal_access_token with permissions=read_api returns GitLab 500 on this 19.8 instance; read_project and read_job work. Warden's spec test reports this as "GitLab answers 500 to a permission it does not know". Documented, not filed.
- Finding: spiffe groups must use the fact name spiffe_id (not sub); the built-in facts are spiffe_id, trust_domain, path, svid, audiences.
- Warning from Warden: storing a personal_access_token in a source is refused under keyless_enforcement_level=enforce.

### W4 (#364) lifecycle/audit: PARTIAL
- Role removal ends access: 200 before `warden role delete ws-a`, 403 "role not found" after, with the same SVID. PASS for the role-removal check.
- Audit file enabled (file device). Request and response lines written for each login and gateway call, with decision/status_code. Allow line for path role/ws-a/gateway/api/v4/projects/34 seen.
- NOT RUN: token deletion at lease end (reason: TTL 120s test not run; GitLab was unavailable for part of the session, see below).
- NOT RUN: minted-token revocation at Warden (reason: no revoke API checked).
- NOT RUN: audit completeness count (reason: audit format not checked line-by-line against the request count).

### W5 (#365) local unit and resources: NOT RUN as a unit
- systemd unit not installed (reason: per the task, the unit need not be installed; no host systemctl run).
- Resource sample (dev-mode Warden, idle, few minutes): RSS ~105 MB, CPU 0.1-0.3%. SPIRE server RSS ~108 MB, agent ~70 MB. Load test (hey 1000 logins): NOT RUN (reason: hey not installed).
- Restart with static seal, non-root user check: NOT RUN (reason: dev mode, no seal file; no systemd).

### Shared-infrastructure incident
- The local GitLab pod (gitlab/gitlab-5bdc4c889d-t7t6z) was OOMKilled repeatedly during the run (exit 137) and returned 503 for several minutes. The cleanup step was killed by it. Not repaired (shared). Consequence: the test objects are STILL PRESENT: projects 34/35, group 63 and bot 32 (zero-poc-bot). Lab PATs 233 revoked; 234, 239, 241 may still be active (the revoke step was killed before confirming). The pre-existing PAT 232 (poc16-bot) was not touched.

### Decision
Not all checks PASS (W3 partial, W4 partial, W5 not run, cleanup incomplete). Not merged. Remaining work: finish W3 checks 3-6, W4 lease/audit, W5 unit and load, and cleanup of the GitLab objects once the pod is stable.
