# PoC 44: git fetch and push through a gate that holds the forge token (#199)

## Question

A token grant cannot place `Authorization: Basic`, which git over HTTPS needs on gitlab.com (PoC 43, C66). Can the sandbox work without any forge credential for git, when fetch and push go through a gate that adds the token and knows the sandbox by its identity?

## Chain

```
git in the sandbox -> http://host.openshell.internal:18090/git/<project>.git/...
  supervisor: token grant for the sandbox's identity (JWT-SVID) -> Authorization: Bearer <granted token>
gate (PoC 09 zero-cp, /git/): granted token -> SPIFFE ID -> the sandbox's repo list
  only info/refs (upload-pack, receive-pack), git-upload-pack, git-receive-pack of listed repos
  adds Authorization: Basic oauth2:<forge token> -> https://gitlab.com/<project>.git/...
```

Runs on the installed setup (`zero install --identity`), per installed runtime one throwaway sandbox made without a provider; the profile `profile.yaml` is attached to the running sandbox.

## Result: 26 PASS, 0 FAIL (podman and rootless Docker, OpenShell 0.1.10, SPIRE 1.12.4, gitlab.com)

| Check (per runtime) | Result |
|---|---|
| before the provider the gate is closed; the forge itself is closed | PASS |
| refs of the workspace's repo through the gate, no credential in the sandbox | PASS |
| repo outside the workspace refused (403) | PASS |
| path that is no git operation refused (403); forge API through the gate refused (403) | PASS |
| without the sandbox's identity (from the host) the gate refuses (401) | PASS |
| `git clone` and `git fetch` through the gate | PASS |
| `git push` through the gate reached the forge (commit found on the forge) | PASS |
| `git clone` of a repo outside the workspace fails | PASS |
| forge token and placeholder in no environment or file of the sandbox, no credential in the remote URL | PASS |
| gate log names the sandbox's SPIFFE ID per git request | PASS |
| entry removed: git through the gate fails closed (502) | PASS |

## Findings

- git needs no credential helper and no key in the URL: it sends no `Authorization` header, the supervisor adds the granted one.
- Smart HTTP is stateless (git `gitprotocol-http`, `gitprotocol-v2`), so a plain reverse proxy that passes the three requests serves clone, fetch and push.
- The token is checked by the forge as before: the gate's token covers only the workspace's projects.

## Limits

- The gate here is the PoC 09 stand-in, not zero-cp's push gate: no ref rules, no size limits, no pipeline rules on push.
- One forge (gitlab.com), fine-grained token of one project. No LFS, no large repository.
- The granted token is a bearer value that lives for a minute at the gate; it never leaves the supervisor.

## Run

```
TMPDIR=$HOME/.cache/zero-poc44 KEEP=$HOME/.cache/zero-poc44/keep pocs/44-git-through-gate/run.sh
```

Needs `glab` logged in, SSH push access to the test project (to check and delete the test branch), about 4 minutes.
