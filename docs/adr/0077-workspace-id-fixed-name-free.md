---
status: accepted
date: 2026-12-16
deciders: bree
requirements: [Z-INV-4]
---

# 0077 — A workspace has a fixed ID; its name is the user's and has no technical limits

## Context

zero built every technical name from the workspace name: the OpenShell sandbox `zero-<workspace>`, the state directory, the providers, the input copy, the SSH alias, token names, the model proxy's tool names and the session branch. Every one of those systems' rules limited the name; OpenShell allows sandbox names of at most 19 characters (`MAX_ROUTABLE_NAME_LEN`, ai-openshell/openshell#2651), which left 14 for the workspace, while zero accepted 40 and only learned of the limit at `openshell sandbox create`, after minting a GitLab token (#237). A rename was not possible.

OpenShell sandbox labels and annotations can only be changed on a stopped sandbox through the gRPC call `SandboxUpdates/UpdateSandbox` (OpenShell 0.1.13); the CLI has no command for it.

## Decision

1. **Name and ID.** A workspace has a **name**, chosen by the user, and an **ID**, made by zero once and never changed.
   - Name: any text the user wants; unique; not empty; at most 100 characters; no control characters or line breaks; no space at either end; not starting with `-`.
   - ID: `z-` and 12 hex digits from `crypto/rand` (14 characters). Every technical name is built from the ID: state directory `~/.local/state/zero/<ID>`, OpenShell sandbox `<ID>`, providers `<ID>-<kind>`, input copy, SSH alias, token names `<ID>@<hostname>/<machine id>/<nonce>` (ADR 0076), the model proxy's tool names.
2. **The mapping is zero's, not the user's.** `~/.local/state/zero/workspaces.yaml` (XDG state, next to the state directories) maps each name to its ID, written only by zero, atomically, under its own lock. The user's `~/.config/zero/config.yaml` does not change.
3. **Made first.** zero records the ID of a new workspace before any other side effect.
4. **Old workspaces.** A name without an entry whose state directory `zero-<name>` exists gets the ID `zero-<name>`, recorded once; its sandbox keeps running. If `zero-<name>` is longer than OpenShell accepts, it never had a sandbox: zero cleans up what the failed start left (recorded tokens revoked by ADR 0076 rules, providers, input copy, state), says so in one line, and gives the workspace a new ID.
5. **Rename.** `zero workspace rename OLD NEW` (and the workspace screen) changes the name in the config and in the mapping; the ID, the sandbox and everything built from the ID stay. It works with a running sandbox. Nothing is remembered per directory (ADR 0083).
6. **Renamed by hand.** A name in the config without an ID while an ID's name is gone from the config: zero asks whether it was renamed (the workspace screen asks before a start, #238). Without a terminal it refuses with the command (`zero workspace rename OLD NEW`, or `zero -w OLD workspace rm` for the old one). It never guesses: a wrong guess would hand a workspace another one's sandbox and token.
7. **Removed.** `zero workspace rm NAME` removes the mapping entry with the state.
8. **Nothing in OpenShell's metadata.** zero writes no label or annotation that could go stale. The name lives in one place.
9. **Session branch.** Until #230 (one branch per merge request, ownership per workspace) is built, the session branch of a new workspace is `zero/<ID>`; an old workspace keeps `zero/<name>`. #230 records ownership by ID, so it survives a rename.

## Consequences

- Workspace names have no technical limits; long folder names need no question.
- A rename never touches the sandbox, GitLab or OpenShell.
- `openshell sandbox list` shows IDs; `zero ls` and the workspace screen show names.
- One more file in zero's state; losing it is recovered by rule 4 for `zero-` IDs, and by rule 6 (ask) otherwise.
- Rule 4's cleanup of a too-long legacy start happens only on `zero up`/create: zero ensures an ID only for commands that create or start a workspace; reading commands record nothing.
- Supersedes the `zero-<workspace>` naming of ADR 0061 for new workspaces.

## Upstream

- OpenShell CLI has no command for `SandboxUpdates/UpdateSandbox` (labels, annotations of a stopped sandbox): `ai-docs/upstream/openshell-sandbox-update-cli.md`. Not needed by this decision.

## Amendment (2026-12-30)

Rule 4 (old workspaces) is withdrawn. A `zero-<name>` state directory is no longer mapped to an ID, and `zero-*` state is not read by `StateDirs`, `Lookup`, `Assign` or `Adopt`. The too-long cleanup for a start under an old name goes with it. Workspace IDs are `z-<12 hex>` only. Pre-release state is rebuilt with `zero rm` and `zero up`.
