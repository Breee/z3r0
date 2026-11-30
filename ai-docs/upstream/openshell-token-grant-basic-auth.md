# Token grants cannot fill `Authorization: Basic` (git over HTTPS)

Project: NVIDIA/OpenShell. Kind: feature request. Status: draft, not submitted. Caveat C66, zero issue #196, PoC `pocs/43-forge-token-grant/`.

## Problem

A provider profile credential with `token_grant` places the granted value as `Authorization: Bearer <token>` (`auth_style: bearer`) or as the raw value of a header (`auth_style: header`). The value must be one token without a space. Git over HTTPS on GitLab (and other forges) accepts a token only as `Authorization: Basic base64(<user>:<token>)`. So a sandbox cannot get its git credential from a token grant; it needs a stored credential, which supports Basic.

## Repro (OpenShell 0.1.10, podman and rootless Docker, SPIRE 1.12.4)

1. Profile with a credential `auth_style: header`, `header_name: Authorization`, `token_grant` (client_credentials, jwt-spiffe), endpoint `gitlab.com:443`.
2. Token endpoint answers `{"access_token": "Basic <base64 of oauth2:TOKEN>", "token_type": "Bearer"}`.
3. In the sandbox: `curl https://gitlab.com/<project>.git/info/refs?service=git-upload-pack`.

Actual: 502; supervisor log `Token grant failed code=unclassified ... stage=token_endpoint upstream_http_status=200`.

With `auth_style: bearer` and the plain token GitLab answers 401 on the git path (200 on `/api/v4`).

## Expected

A way to have a granted token placed as Basic, for example `auth_style: basic` with a `username` field on the credential (the supervisor builds `Basic base64(username:token)`), as stored credentials already allow.

## Code

- `crates/openshell-core/src/oauth.rs` `validate_access_token` (token68 check)
- `crates/openshell-supervisor-network/src/l7/token_grant_injection.rs` `token_grant_header`

## Searched

2026-11-30, issues and pull requests: "token grant basic", "token_grant auth_style", "token grant git": nothing found. Latest release 0.1.10.
