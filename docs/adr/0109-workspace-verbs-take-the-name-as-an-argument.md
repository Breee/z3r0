---
status: accepted
date: 2026-12-31
deciders: Julian Wachter (owner)
requirements: [P4, P5, G7]
---

# 0109. The workspace verbs take the workspace name as an argument, not -w

Replaces the workspace-naming part of ADR 0097: the `workspace` verbs `create`, `add`, `drop`, `rename`, `rm` and `inspect` no longer take the workspace from `-w`. Refers to #570.

## Context and Problem Statement

ADR 0097 named the workspace with `-w NAME` for every `zero workspace` verb: `zero -w app workspace create`, `zero -w old workspace rename new`, `zero -w app workspace rm`. The daily commands (`up`, `opencode`, `ps`, `logs`, `down`, `rm`) need `-w` or the current directory, because they act on a sandbox the user is already in. The management verbs name a workspace that may not exist yet (`create`), so the name is the object of the command, and a user reads `zero workspace create app ~/src/app` as one sentence. With `-w`, the name sits before the noun and the verb has to be remembered as "the name goes first".

## Decision Drivers

* P5: a user can read the command; the name follows the verb it acts on.
* P4: `create` needs a name before any directory exists; the form must be the same for every management verb.
* P2: one way to name a workspace per verb family; no alias for the old form.
* ADR 0097 kept `-w` for daily commands; this decision does not change them.

## Considered Options

* Keep `-w` on every `workspace` verb (ADR 0097 as written).
* The name as the first positional argument of every verb that acts on one workspace, `-w` refused there.
* Positional name, but keep `-w` as an alias.

## Decision Outcome

Chosen option: the second, because the name then reads as the object of the verb, and the daily commands keep `-w` unchanged.

- `zero workspace create NAME [PATH...]`, `add NAME [PATH...]`, `drop NAME [PATH...]`, `inspect NAME [-o json|yaml]`, `rename OLD NEW`, `rm NAME [-y]`.
- `zero workspace ls [-o json|yaml]` takes no name.
- `-w` on any `zero workspace` verb is refused with exit 2, and the hint names the form with the positional name (G7). No alias, no shim: `zero -w app workspace rm` is no longer accepted.
- Daily commands are unchanged: `-w NAME` or the workspace the current directory is in (ADR 0083, ADR 0097).
- Shell completion: the first argument of the name-taking verbs completes workspace names, as `-w` already did.
- The `rm` question and the `rename` hint print the new form; the uninstall purge runs `zero workspace rm NAME -y`.

## Consequences

* Scripts that use `zero -w NAME workspace VERB` break. zero prints the new form where it refuses the old one.
* (+) The name is visible in the command and in the help of each verb.
* (-) `-w` means something different for `zero workspace` and for the daily commands in one respect: the verbs refuse it. The help states it.
* (~) Docs and the TUI hints use the new form; other `-w` lines in docs stay for daily commands.

## Confirmation

`cmd/zero` tests: `TestCommandLayout` (verb arguments), `TestWorkspaceVerbsRefuseDashW` (every verb refuses `-w` with the new form), `TestWorkspaceVerbsNeedTheirArguments` (a missing or extra name exits 2). `internal/zero` tests run the verbs with the name as the first argument.

## Pros and Cons of the Options

### Keep -w on the workspace verbs

* (+) No change; one flag names the workspace everywhere.
* (-) `create` and `rename` read as "the workspace from the flag, then the verb", which is not how a user says it.

### Positional name, `-w` as an alias

* (+) Old scripts keep working.
* (-) Two ways to do one thing (P2). Not allowed before the first release.

## More Information

Issue #570. Replaces the workspace part of ADR 0097; ADR 0083 (the workspace is -w for daily commands) stands.
