---
status: proposed
date: 2026-05-01
deciders: bree
requirements: [Z-INV-2, Z-RULE-1]
---

# 0086 — Decide the shared workspace source format

## Context and Problem Statement

Teams want to version and share zero workspace definitions in Git (issue #270). Today a workspace file lives under the user's `workspaces.d/`, and zero has no portable definition that works across developer checkouts, no way to name a shared source, and no sync. The format of a shared source, and which fields may travel through Git, must be fixed before code is written.

## Decision Drivers

* Machine-specific paths, identity, credentials, approvals and sandbox state stay local (issue #270 GOOD).
* Capabilities, not ambient authority (Z-INV-2): a sync must not widen an approved policy.
* One strict schema for local and shared workspace files.
* Reuse the user's existing `gh`/`glab` login; no second credential store.

## Considered Options

* Option A: a Git-backed source is a directory of `workspaces.d/<name>.yaml` files, read-only to zero, with a separate local mapping file for checkout paths.
* Option B: shared definitions embed absolute local paths and are merged into the user's config.
* Option C: a database or package registry instead of Git.

## Decision Outcome

Chosen option: "A", because it keeps reviewed policy in Git, keeps machine data out of the shared repository, and needs no new service.

1. **Source types.** `~/.config/zero/config.yaml` lists sources: a local directory, a GitHub repository (`OWNER/REPO`) or a GitLab project (`GROUP/PROJECT`).
2. **Layout.** A source holds one workspace per `workspaces.d/<name>.yaml`, using the same strict schema and unknown-key rejection as local files.
3. **Local-only fields.** Credentials, API keys, workspace IDs, remembered directory choices, approvals, runtime decisions, tokens, sandbox state and logs never appear in a shared file and are never imported from it.
4. **Portable references.** Shared files name repositories by portable reference. Each user maps a reference to a local clone in their own config; a missing mapping produces the command or config edit that fixes it.
5. **Duplicates.** A workspace name present in two sources is a hard error that names every source. No priority order and no silent merge.
6. **Read-only.** zero never writes into a shared source. A local change is an explicit override file in the user's config directory.
7. **Approvals stay local.** Sync alone never widens an approved policy. `zero up` (or `--approve`) asks for or refuses widening as today.
8. **Fail closed.** A failed clone, pull, parse, schema or duplicate check keeps the last validated revision usable offline and names the failing source and path.
9. **Scope.** Pull and sync only. No `publish`, no automatic commit or push, no shared secrets, approvals or runtime state.

## Consequences

* (+) Teams review workspace policy in Git; developers keep paths and credentials private.
* (+) One schema; no new credential path.
* (-) Mapping files are one more local file a developer must maintain.
* (~) The CLI commands (`zero config add|sync`) and the TUI view are follow-up work and are not decided here.

## Confirmation

Unit tests for local and Git-backed loading, duplicate names, invalid YAML, unknown keys, offline fallback, path mapping and read-only behaviour (issue #270 DONE list). Reviewed by a human against this ADR before implementation.

## Pros and Cons of the Options

### Option A: Git directory, read-only, local mapping

* (+) Reviewable in Git; no secrets in the repo.
* (-) Mapping step needed per developer.

### Option B: embedded absolute paths merged into user config

* (+) Simple.
* (-) Leaks machine paths; merges silently; breaks Z-INV-2.

### Option C: registry service

* (+) Central.
* (-) New service and new credential store; out of scope.

## More Information

* Issue #270 (Share and sync workspace definitions from Git).
* ADR 0083 (workspace naming), ADR 0082 (workspace config holds the policy).
* Open question: the exact mapping file location and the TUI selection flow are not decided.
