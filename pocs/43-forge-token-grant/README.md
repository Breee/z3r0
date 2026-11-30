# PoC 43: forge token from the token grant (#196)

Question: with the identity part on, can the forge token of a sandbox be granted per request for its identity, like the model proxy key (PoC 42), so OpenShell stores no forge credential?

Answer: for the forge API yes, for git over HTTPS on gitlab.com no (caveat C66).

## Setup

- Installed identity part (`zero install --identity`), OpenShell 0.1.10, runtimes podman and rootless Docker.
- Per runtime one sandbox without a provider, SPIRE entry as `zero up` makes it.
- A fine-grained GitLab token (read_project, read_code, download_code on one project), revoked at the end.
- Two token endpoints (PoC 09 zero-cp): one grants the plain token, one grants `Basic base64(oauth2:<token>)`.
- `api.yaml`: grant profile, `auth_style: bearer`, endpoint `<forge>:443` path `/api/**`.
- `git.yaml`: grant profile, `auth_style: header` (`Authorization`), endpoint `<forge>:443` path `/<group>/**`.
- One profile is attached at a time.

## Result: 20 PASS, 0 FAIL (10 per runtime)

| Check | Result |
|---|---|
| before the providers the forge is closed | PASS |
| API profile: API answers without a token in the sandbox | PASS |
| a token the agent sends itself is replaced | PASS |
| path outside the profile is closed (403) | PASS |
| token endpoint granted to the sandbox's identity | PASS |
| token and placeholder in no environment or file of the sandbox | PASS |
| git profile: the supervisor refuses the git path (502) | PASS |
| the git token endpoint did grant (the refusal is the supervisor's) | PASS |
| supervisor log: `Token grant failed code=unclassified ... stage=token_endpoint upstream_http_status=200` | PASS |
| entry removed: API fails closed (502) | PASS |

## Findings

- gitlab.com accepts a token for git over HTTPS only as `Authorization: Basic base64(<user>:<token>)`. Measured on `info/refs?service=git-upload-pack`: `Bearer`, `token`, `PRIVATE-TOKEN`, `JOB-TOKEN` give 401, Basic gives 200. The API accepts `Bearer`.
- An OpenShell 0.1.10 token grant places the granted value as `Bearer <token>` or as the raw header value, and the value must be one token without a space (`crates/openshell-core/src/oauth.rs` `validate_access_token`, `crates/openshell-supervisor-network/src/l7/token_grant_injection.rs` `token_grant_header`). `Basic <base64>` is refused. Stored credentials do support Basic.
- So the forge token for git stays a stored credential held by OpenShell (as today). Caveat C66, report draft `ai-docs/upstream/openshell-token-grant-basic-auth.md`.

## Limits

- Both profiles attached at the same time on one host were not shown (one attempt: API got no answer).
- One forge (gitlab.com), client curl and git.

## Run

```
TMPDIR=$HOME/.cache/zero-poc43 KEEP=$HOME/.cache/zero-poc43/keep pocs/43-forge-token-grant/run.sh
```

About 4 minutes. Needs glab logged in, the identity part installed.
