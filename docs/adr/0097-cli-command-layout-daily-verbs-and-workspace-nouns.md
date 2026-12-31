---
status: accepted
date: 2026-05-01
deciders: Breee
requirements: [P4, P5, G7]
---

# 0097. The command layout: daily verbs at the top, workspace management under `workspace`, the workspace named with -w

Partly superseded by ADR 0109: the `workspace` verbs take the workspace name as an argument, not `-w`.

## Context and Problem Statement

The command line grew by addition. `zero ls` lists sandboxes, `zero status` shows one workspace, `zero workspace list|new` manages workspaces with positional names, `zero web` duplicates `zero opencode --web`, and `attach`, `code` and `pause` are aliases of other commands. A user cannot guess a name without reading the help (#404). Tab completion did not exist beyond bash's `completion bash`, and nothing installed it.

## Decision Drivers

* P5: one concept per word; a user can guess the next command.
* P1: follow the conventions of the tools zero is used beside (docker and kubectl: `ps`, `logs`, `<noun> <verb>`).
* P2: one way to do a thing; no aliases.
* The workspace is named the same way everywhere: `-w NAME` (ADR 0083).

## Considered Options

* Keep the old names and add aliases.
* Rename to a `<noun> <verb>` tree for everything, including `up` and `opencode`.
* Daily verbs at the top level; management under `workspace`; the workspace always named with `-w`.

## Decision Outcome

Chosen option: the third, because the daily commands are short verbs used many times a day, and management is rare enough to sit under one noun.

- Daily, top level: `up`, `opencode`, `vscode`, `copilot`, `claude`, `run`, `ps` (replaces `ls`), `logs`, `down`, `rm`.
- Management, under `workspace`: `ls`, `create`, `inspect` (replaces `status`), `add`, `drop`, `rename`, `rm`.
- The workspace is named only with `-w NAME` (or is the one the current directory is in). No positional workspace name: `zero -w app workspace rename new`, `zero -w app workspace rm`.
- Removed without aliases: `zero web` (use `zero opencode --web`), `zero status`, `zero ls` (top level, now `ps`), `attach`, `code`, `pause`, `workspace list`, `workspace new`.
- `ps`, `workspace ls` and `workspace inspect` take `-o json|yaml`.
- Shell completion: `zero completion bash|zsh|fish` prints the script. `sudo zero install` writes the three scripts to the system directories (bash-completion, zsh site-functions, fish vendor completions); `sudo zero uninstall` removes them. The scripts complete commands, flags, `-w` workspace names and command arguments.
- `zero auth` and `zero config` are not part of this decision: `config` has its own design, and `auth` waits for a provider that works beyond GitLab.

## Consequences

* Scripts and notes that used the old names break. zero prints the new name where it refuses an old one (G7).
* Completion files are written by root and belong to the system, not the user; uninstall removes them.
