---
status: superseded
date: 2026-12-16
---

# 0080 — the directory picks the workspace, by a remembered choice

Superseded by [ADR 0083](0083-the-workspace-is-named-with-w.md) (2026-12-24).

## Context

A repo often belongs to several workspaces. A workspace is usually a set of repos that belong together (for example `platform` holds `infra`, `apps` and `cluster`; `cluster-ops` holds `infra` and `argocd`). Single-repo workspaces are rare.

Today (ADR 0077 and `internal/workspace/config.go` `Resolve`) a command picks the workspace in this order: `-c`, `ZERO_CONTEXT`, the directory (only if it is in exactly one workspace), the global "current" (only if the directory is in several and current is one of them), else the global current. `zero switch` and `zero ctx use` set the global current, so in a directory that belongs to one workspace they have no effect. A global current also lets a destructive command (`rm`, `down`) act on a workspace the user did not pick in this directory.

## Decision

1. **The directory decides.** A directory in one workspace uses that workspace. A directory in several workspaces asks the user, once, and remembers the answer for that directory.
2. **The question lists every choice.** It offers "new workspace: only this repo" and each existing workspace that holds the directory, with the repos of each. The current directory's repo is marked `*` in every list and the header uses its name.
3. **New workspace only this repo** creates a workspace named after the repo (`workspace.Name` of the directory; a numeric suffix if the name is taken), with only that directory. It is kept in the list for that directory afterwards.
4. **The remembered choice** lives in zero's state directory, next to the workspace IDs (ADR 0077), keyed by the directory's absolute path. It is not in the config, which stays a plain list of names and directories.
5. **`zero switch [NAME]`** sets the remembered choice for the current directory. Without a name it opens the question. Outside any workspace directory it stops and says to use `-c NAME`.
6. **`zero ctx use` and the global "current" are removed.** The workspace screen has no "current" marker; it opens on the row of the current directory, if there is one.
7. **`-c NAME` and `ZERO_CONTEXT` are unchanged.** They do not change the remembered choice.
8. **Without a terminal** a directory in several workspaces without a remembered choice stops and names the options: `zero -c NAME …`.

## Consequences

- Commands never act on a workspace the user did not pick for this directory, unless they name it with `-c` or `ZERO_CONTEXT`.
- `zero ctx use` is a breaking change; scripts use `-c` or `zero switch` from the directory.
- ADR 0077 rule 5/`ctx use` wording and the user guide (`commands.md`, "Which workspace a command acts on") change with this ADR.
- `zero ctx use` is removed rather than kept as an alias; one command sets the directory's choice.
