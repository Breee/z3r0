---
status: accepted
date: 2026-12-24
deciders: bree
requirements: [Z-OS-3]
---

# 0083 — the workspace is named with -w

Supersedes ADR 0080.

## Context

ADR 0080 let the directory pick the workspace: a directory in one workspace used it, a directory in several asked once and remembered the answer per directory, and `zero switch` set that memory. The user decided against a remembered choice and against `zero switch`: a choice kept in a state file is hidden from the command line and surprises the person who forgets it. Commands that act on a sandbox also must not guess from the directory alone.

## Decision

1. **`-w NAME` names the workspace** a command acts on. It replaces `-c`, `--context` and `ZERO_CONTEXT` (breaking; no alias). `-w` always wins and never asks.
2. **Without `-w`, a directory that belongs to workspaces asks**, at a terminal. The question lists the matching workspaces with their directories; the directory's own repo is marked `*`. A single match still asks. The answer is used for this command only; nothing is remembered.
3. **Without `-w` and outside any workspace directory** the command stops and names `-w NAME` and `zero workspace list`.
4. **Without a terminal** (scripts, agents) a directory that belongs to workspaces uses the current workspace (the one that lists this directory as its own) if there is one, as before; otherwise it stops with the same hint. It never prompts. The question's default (Enter) is that same current workspace.
5. **`zero workspace list`** lists the workspaces and their directories. `zero workspace new|add|drop|rename|rm` are unchanged, apart from `-w`.
6. **Removed:** the remembered choice per directory, `zero switch`, `zero ctx use`, the global "current", the `*` marker of the screen, and the `w` key of the workspace screen. The screen opens on the row of the current directory when it holds one, else on the first row.
7. The one question is the code path for every command (`selectWorkspace` in `internal/zero/select.go`). Nothing else resolves a workspace.

## Consequences

- A command acts on a workspace only when the person named it (`-w`), or picked it from the question in this directory.
- Scripts and agents always name the workspace with `-w NAME`.
- The state file `workspaces.yaml` holds no directory choices any more.
- ADR 0080 is superseded; ADR 0077 keeps the IDs and the rename rules.
