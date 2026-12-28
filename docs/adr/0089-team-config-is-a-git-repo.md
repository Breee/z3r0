---
status: proposed
date: 2026-12-28
deciders: bree
requirements: [Z-INV-3, Z-INV-4]
---

# 0089 — the team config is a git repo with MR-reviewed changes

Status: proposed. Builds on ADR 0082 (the workspace config holds the policy) and ADR 0074 (workspaces in their own files). Custom config paths (ZERO_CONFIG, ZERO_WORKSPACES_DIR, --config) are decided in ADR 0088 and are not repeated here.

## Context

The workspace config holds each workspace's policy (ADR 0082). Today it lives only on one machine, so a policy change is made silently and cannot be reviewed by the team. A team needs three things: a shared history of policy, a review step before a policy change takes effect, and a way to see who changed what.

## Decision

1. The team config is a git repo at `~/.config/zero`. It holds `config.yaml` and `workspaces.d/`. A `.gitignore` excludes backups.
2. A zero command that changes config (a) pulls the repo, (b) makes the change, (c) commits it, (d) pushes it to a branch `zero/config-<user>-<date>`, and (e) opens a merge request for that branch. The change is not live for the team until the MR is merged.
3. Pull rule (fail closed): zero pulls before each change. If the pull conflicts or fails, zero does not change the config. Conflicts are resolved git-style, by the user, with rebase. zero never auto-resolves a conflict and never force-pushes. zero prints the exact commands:

   ```
   $ zero config set workspaces.dev.policy.capabilities ci.run
   zero: pull of ~/.config/zero conflicts; config not changed.
   Resolve, then retry:
     git -C ~/.config/zero status
     git -C ~/.config/zero rebase --continue   # after fixing and git add
     git -C ~/.config/zero rebase --abort      # to give up the rebase
   ```

   The user runs `git rebase` by hand, then repeats the zero command. A rebase that is still in progress makes zero refuse again, with the same commands.
4. MR rule: one branch and one MR per change. zero never pushes to `main` and never merges the MR.
5. Refused, always:
   - Secrets are never committed. Tokens and keys stay out of the repo.
   - Machine state is not committed. It lives under `~/.local/state/zero`.
   - Backups are excluded by `.gitignore`.
6. Pull frequency (proposed, open point): zero pulls on config-changing commands and on `zero up`. It does not pull on every command. Reason: read-only commands do not depend on a fresh policy, `zero up` starts a workspace under the current policy and must see the latest, and a pull on every command adds latency and network use to commands that never touch the config.

## Consequences

* (+) Policy changes have history, an author, and a review step (the MR).
* (+) A stale or conflicting local config cannot silently overwrite the team's policy (fail closed). The user resolves conflicts with rebase; zero never force-pushes.
* (+) A secret cannot reach the team repo by accident, because the commit excludes it.
* (-) A change needs a reachable forge and an MR review before it is live, which slows urgent fixes.
* (-) Pulling only on config-changing commands and `zero up` means a long-running session can run on an older policy until its next `zero up`.
* (~) The build steps are tracked in an issue (see More Information).

## Confirmation

* Tests: a change with a clean pull commits, pushes to `zero/config-<user>-<date>` and opens an MR; a conflicting pull refuses the change, prints the rebase commands, and writes nothing; zero never runs `git push --force`; a backup file is not committed; a secret in the config is not committed.
* `make adr-check` passes for this ADR.
* Review of the MR flow against this ADR before the build issue is closed.

## Pros and Cons of the Options

### Pull on every command

* (+) Always the latest policy.
* (-) Network on read-only commands; slower; fails offline for commands that do not need the team repo.

### Pull on config-changing commands and `zero up` (chosen)

* (+) Pull happens where the policy matters; no network cost on read-only commands.
* (-) Sessions may run on an older policy until the next `zero up`.

### Direct push to main, no MR

* (+) Simplest.
* (-) No review of policy changes; contradicts the reviewed-policy decision.

## More Information

* ADR 0082 (workspace config holds the policy), ADR 0074 (workspaces in own files), ADR 0088 (custom config paths, feat/config-custom-paths).
* Related branch-per-MR rule: ADR 0085 (proposed, PR #334).
* Build tracking: issue "Team config as a git repo with MR-reviewed changes (build)" (link added when created).
* Open points for the user:
  1. Pull frequency: confirm config-changing commands plus `zero up` (proposed), or every command.
  2. MR host: GitLab or GitHub. The forge is not yet decided for the team config repo.
  3. Branch cap: how many open `zero/config-*` branches per user before zero refuses a new change.
