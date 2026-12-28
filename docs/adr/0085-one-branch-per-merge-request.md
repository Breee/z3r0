---
status: proposed
date: 2026-12-16
deciders: bree
requirements: [Z-INV-2, Z-INV-3]
---
# 0085 — One branch per merge request: zero/<topic>, updated only by the workspace that created it

## Context and Problem Statement

ADR 0030 lets a sandbox push `refs/heads/zero/<name>` and branches below it. git cannot hold `zero/<name>` and `zero/<name>/x` together (file vs. directory), so "and below" is unusable once the session branch exists, and the reverse blocks the session branch. Seen live on 2026-12-16 (#222): `[remote rejected] zero/developer/live-222-… (refname conflict)`. Issue #230 decided option A on 2026-12-16: one branch per merge request, named for its topic. ADR 0077 records workspace IDs (`z-<12 hex>`, or `zero-<name>` for old workspaces); ownership is recorded by ID.

## Decision Drivers

* Branch names say what the merge request is about (reviewers, P4/P5).
* No sandbox can update a branch it did not create; ownership lives only on the host (P3, ADR 0034: the agent is an untrusted pusher).
* One rule, no per-workspace branch prefix.
* git ref conflicts cannot come back.

## Considered Options

* Keep ADR 0030: `zero/<name>` and branches below it, one per sandbox.
* One branch per merge request, `zero/<topic>`, created once and then updated only by the workspace that created it (chosen).
* Per-workspace prefix, `zero/<workspace>/<topic>`.

## Decision Outcome

Chosen option: "one branch per merge request, `zero/<topic>`, with ownership recorded on the host", because it gives meaningful names without a prefix and keeps ownership outside the sandbox.

1. **Naming.** A branch the gate accepts is `refs/heads/zero/<topic>`. `<topic>` is one path segment matching `[a-z0-9][a-z0-9-]{0,62}`. Branches below a second segment (`zero/<topic>/x`) are refused, so the git file/directory conflict cannot occur.
2. **Create.** A sandbox may create any free `zero/<topic>`: a ref update whose old id is all zeros. The gate records the creating workspace's ID.
3. **Update.** A sandbox may update only the `zero/<topic>` branches its workspace created. A push to a `zero/…` branch the workspace did not create is refused, so other workspaces and people cannot be overwritten.
4. **Ownership record.** zero-cp writes the ownership record on the host, per workspace ID, outside the sandbox. It survives `zero workspace rm` and a rename (ADR 0077), so a new sandbox of the same workspace can continue its merge request.
5. **Unchanged.** Deletes, tags and all other refs stay refused (ADR 0030). The identity part is unchanged (ADR 0070).
6. **Migration.** Existing `zero/<workspace>` branches count as created by that workspace (recorded once, for the workspace ID it belongs to). They keep working for updates; new work uses `zero/<topic>`.
7. **Agent instructions.** zero tells the agent: one branch per change, named `zero/<short-topic>`; a merge request from it where the workspace has `gitlab.mr.create`. A refused push names the rule in one line, e.g. "zero/x was not created by this workspace; push a new zero/<topic>".

### Consequences

* (+) Reviewers see meaningful branch names; no sandbox can update a branch it did not create.
* (+) Ownership survives `zero rm` and renames.
* (+) The git ref conflict is impossible by construction (one segment).
* (-) The gate needs a host-side ownership store that must be kept consistent with the forge (a branch deleted on GitLab leaves a stale record).
* (-) A forced update of the agent's own branch is still not detected (as in ADR 0030).
* (~) Amends ADR 0030: the allowed set changes from `zero/<name>` and below to `zero/<topic>` with ownership.
* (~) Open point: a cap on the number of branches per workspace is not decided; it is left for the PoC and a follow-up.

## Confirmation

* PoC against GitLab (`pocs/NN-branch-per-mr/run.sh`, developer2): create own, update own, refused update of a foreign `zero/…` branch, refused update of a branch whose creation was not recorded, refused delete and tag, refused second segment.
* `go test ./internal/gate ./internal/zero -run 'Refs|Owner' -v`.
* `make adr-check` passes.

## Pros and Cons of the Options

### Keep ADR 0030 (`zero/<name>` and below)

* (+) No change.
* (-) Git conflict between the session branch and branches below it.

### One branch per merge request, `zero/<topic>` (chosen)

* (+) Meaningful names; one rule; no prefix.
* (-) Needs host-side ownership record and a PoC.

### Per-workspace prefix `zero/<workspace>/<topic>`

* (+) Namespacing per workspace.
* (-) Reintroduces the directory form and leaks the workspace name into branch names.

## More Information

* Issue #230 (decision 2026-12-16, option A); amends ADR 0030.
* ADR 0077 (workspace ID, rename), ADR 0070 (identity), ADR 0034 (untrusted agent).
* Open point: cap on branches per workspace.
