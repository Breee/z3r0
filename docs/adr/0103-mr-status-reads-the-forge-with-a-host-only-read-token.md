---
status: accepted
date: 2026-05-02
deciders: Julian Löffler
requirements: [Z-INV-1, Z-INV-4]
---

# 0103. The MR status list reads the forge with a host-only, read-only token

Refers to #395, #417, ADR 0020, 0038, 0098.

## Context and Problem Statement

`zero ps` should show, per workspace, the state of the merge requests the gate opened: only open ones, and only those that need the user (failed pipeline, unresolved comments, conflicts, ready to merge). Answering that needs a GitLab API read of MR state. The question is which credential does the read. It must stay on the host, never reach the sandbox, and not be able to push or change anything.

What exists today, checked on this branch and a local self-managed GitLab instance (`<host>`, 2026-05-02):

- `zero auth login gitlab` drives `glab auth login`. The token stays in glab's keyring. zero does not copy it. `zero-cp` (the zero control plane on the host) reads it only to call `POST /user/personal_access_tokens` and to revoke tokens (`internal/forge/gitlab/gitlab.go`). The token of this login is used by zero-cp, not by the sandbox.
- On that local GitLab, the stored glab login for `<host>` answers `401 Unauthorized` on `GET /api/v4/user`. It cannot be used as a read credential until the user signs in again.
- The per-sandbox forge token (`forge.secret`, `internal/zero/forge.go`) is minted for one project with `read_project`, `push_code` and the MR permissions as the workspace needs. It is in the sandbox's state dir, and its value is bound into the sandbox's credential provider. It can push. Reusing it would let the status code read a credential with write rights.
- The merge request the gate opens uses a short-lived token minted for that one call and revoked after it (`internal/zero/mr.go`). It is not stored.

## Decision Drivers

* Z-INV-1: the host decides what runs and what is reachable; the agent does not.
* Z-INV-4: no upstream token enters the sandbox.
* Least privilege: the status read needs `read_merge_request`, `read_pipeline`, `read_job` and `read_project`, not `push_code`.
* Fewest moving parts: reuse what zero already holds if it is enough.
* Comparison: `gh` and `glab` keep the token in the OS keyring (`gh auth status` shows `keyring`) and expose it only to the same user's processes. Both use the stored login for every API call. Neither scopes a token per command; scope comes from the token the user creates.

## Considered Options

* **A. Reuse the stored glab login (keyring) on the host.** No new credential. Its scope is the user's whole account, not read-only. It is 401 on the local GitLab today.
* **B. Reuse the per-sandbox `forge.secret`.** Already on the host. It can push, and it is one per sandbox, so the status would depend on a sandbox's life.
* **C. A new host-only read token, minted by zero-cp for the MR read permissions only, per forge host, stored in the OS keyring, revoked on `zero auth logout`.** Least privilege, one token per host, never in the sandbox.
* **D. The MR state from the gate's own record (`mr.log`) and a poll with a short-lived token per refresh.** No stored token. It mints on every refresh, which adds a GitLab write (token create and revoke) per poll.

## Decision Outcome

Proposed: **option C.** zero-cp holds one read-only token per forge host, with the permissions `read_merge_request`, `read_pipeline`, `read_job` and `read_project` only, stored in the OS keyring on the host (never in the sandbox state dir). It is created at `zero auth login` time with the user's approval, and revoked by `zero auth logout`.

Rules:

1. The token is host-only. It is never bound into a sandbox's credential provider, never written to a sandbox state dir, and never printed. Tests check that the sandbox state and logs do not contain it.
2. The token cannot push, create or change anything. Its permissions list is fixed in code and checked by a test.
3. Rotation: the token expires in 30 days; zero warns in `zero doctor` and `zero ps` when it is within 3 days of expiry.
4. Revocation: `zero auth logout` revokes it on the forge and removes it from the keyring.
5. The status is computed on the server (the `/v1` API, `docs/api/openapi.yaml`); the TUI only renders it (boundary test).

Built in small form (this PR): zero auth login now also mints this host-only read token and stores it in the OS keyring; zero auth logout revokes it and removes it from the keyring. The `zero ps` display of MR status itself is a follow-up (ADR scope is the credential decision).

## Threat row

| Threat | Primary defense |
|---|---|
| Agent reads the MR status token | host-only token, never bound into a sandbox, tests check the sandbox state and logs |
| Status token used to push | read permissions only (`read_merge_request`, `read_pipeline`, `read_job`, `read_project`); a test checks the list |

## Consequences

* (+) The status check cannot write to the forge; a leaked token reads MR state only.
* (+) The sandbox never sees the token.
* (-) The user signs in once more for the read token (`zero auth login` creates it).
* (-) One more token to rotate and revoke.
* (~) Option D is kept as the fallback if the user does not want a stored token.

## Confirmation

A test lists the permissions of the status token and fails if one is not a read permission (`TestStatusPermissionsAreReadOnly`, `internal/forge/gitlab/gitlab_test.go`). `zero auth login`/`logout` tests check the token reaches the OS keyring and nowhere else (`internal/forge/gitlab/auth_test.go`). Not yet run: a PoC against a live GitLab instance pasting real `zero auth login`/`logout` output; that stays open for a follow-up.
