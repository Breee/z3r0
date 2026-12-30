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
* **C. A new host-only read token, minted by zero-cp for the MR read permissions only, per forge host, stored in the OS keyring, revoked on `zero auth logout`.** Least privilege, one token per host, never in the sandbox. A second credential to mint, rotate and revoke, next to the login zero already drives.
* **D. The MR state from the gate's own record (`mr.log`) and a poll with a short-lived token per refresh.** No stored token. It mints on every refresh, which adds a GitLab write (token create and revoke) per poll.

## Decision Outcome

**Option A, revised: the TUI reads MR status through the existing `glab` login session zero-cp already drives — no second token.** The user decided against a separate stored credential: one login is simpler, and zero-cp already holds and revokes it. `zero-cp` calls the GitLab API for the status read the same way it already does for `zero doctor` and for minting the per-sandbox forge token: through `glab`'s session for the signed-in host. When that session cannot read (401, as on the local instance today, or not signed in at all), the status read fails the same way any other `glab`-backed call fails today, and `zero ps`/`zero doctor` say so; the fix is `zero auth login`, nothing new.

Rules:

1. No new token is minted and no new credential is stored for MR status. There is one GitLab sign-in per host (`zero auth login`/`zero auth logout`), as before this ADR.
2. The MR-status read never reaches the sandbox: it runs on the host (`zero-cp`), with the host's `glab` session, exactly where `zero doctor` and the forge-token mint already run.
3. The status is computed on the server (the `/v1` API, `docs/api/openapi.yaml`); the TUI only renders it (boundary test). The CLI and the TUI are both clients of that one API; neither prompts for a credential — the API never prompts.
4. `zero auth logout` ends the session the status read used, same as it does today for everything else `glab` backs.

Option C (a second, read-only token minted and kept in the OS keyring) was considered and specified in an earlier draft of this ADR; the user rejected it as one credential too many for what the existing login session already answers. Option B stays rejected: the per-sandbox token can push. Option D stays the fallback if a later need (e.g. a session that truly cannot read MR state) reopens the question.

## Threat row

| Threat | Primary defense |
|---|---|
| Agent reads the login session used for the MR status read | the session lives on the host only (`zero-cp`/`glab`), never bound into a sandbox, never written to sandbox state; tests check the sandbox state and logs |
| Status read used to push | the status read only ever calls read endpoints; it mints no credential of its own, so there is no separate permission list to narrow — the session's own scope is whatever `zero auth login` granted, unchanged by this ADR |

## Consequences

* (+) Nothing new to rotate, store or revoke: one login, as before.
* (+) The sandbox never sees the session; it never did.
* (-) The status read's privilege is whatever the user's `glab` login already carries (today: the whole-account scope `glab auth login` grants), not narrowed to read-only. Option C stays available if that is later judged not good enough.
* (~) Option D is kept as the fallback if a narrower credential is needed later.

## Confirmation

A boundary test checks that the TUI only renders the status the `/v1` API answers, and never reads a forge credential itself. No new token-permission test is needed: no new token is minted. Not yet run: a PoC against a live GitLab instance pasting real `zero ps` output of the status read through the existing session; that stays open for a follow-up, together with the status read's own implementation.
