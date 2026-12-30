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
