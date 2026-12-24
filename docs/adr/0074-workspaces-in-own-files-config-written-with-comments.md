---
status: accepted (Superseded by ADR 0082 for policy source)
date: 2026-12-14
deciders: bree
requirements: [Z-INV-1]
---

# 0074 — Workspaces may live in their own files; zero writes config with comments and keeps the user's

> Superseded by ADR 0082 for policy source: the workspace config holds the policy, not `.zero/policy.yaml`.

Amends 0049 (one config file) and 0071 (the screen writes it). Split from 0073.

## Context

`~/.config/zero/config.yaml` holds the user's workspaces (0049); the screen and the first run edit it (0071). Two wishes came up on 2026-12-14: people who manage or sync many workspaces want one file per workspace, and entries zero writes should explain themselves in the file. Today `Config.Save()` (`internal/workspace/config.go`) writes the file with a struct `yaml.Marshal`, which drops every comment, including the user's.

## Decision

1. **Optional `workspaces.d/`.** A workspace may live in `~/.config/zero/workspaces.d/<name>.yaml` instead of under `workspaces:` in `config.yaml` (the systemd `.d` pattern). The file holds the workspace's fields only. Its base name must be a valid workspace name (`[a-z0-9-]{1,40}`); any other file there is a hard error naming it. A name defined both inline and as a file is a hard error naming both paths; there is no merge. Global keys (`current`, `parts`, `providers`, `endpoints`, …) stay in `config.yaml`. The screen edits a workspace where it lives; a new workspace goes inline, so the default stays one file.

2. **Comments are written and kept.** zero reads and writes its config files (`config.yaml`, `workspaces.d/*`, and `/etc/zero/setup.yaml` from 0073) as a `yaml.Node` tree (go.yaml.in/yaml/v3), never a bare struct `Marshal`. An entry zero creates gets one head comment saying what it is and that zero manages it; sections and entries are annotated, single values are not. zero never removes, rewrites or reorders a comment or key it did not add. A write that would lose a user's comment is a bug.

## Consequences

- `Config.Save()` becomes a read-modify-write on the node tree; `Load()` merges inline workspaces with `workspaces.d/`.
- The repository policy file (`.zero/policy.yaml`, written by `internal/zero/policy.go`) is a different file and not covered here.
- Generated files explain themselves; hand edits and comments survive edits from the CLI and the screen.
