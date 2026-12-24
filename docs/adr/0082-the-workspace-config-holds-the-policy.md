---
status: accepted
date: 2026-12-23
deciders: bree
requirements: [Z-OS-3]
---

# 0082 — the workspace config holds the policy

Supersedes the policy source in ADR 0046 and the `.zero/policy.yaml` file of each directory.

## Context

A workspace's permissions were read from `.zero/policy.yaml` in each of its directories. The forge tools were in the workspace config. Two places held one workspace's permissions, and the file in a repository could be edited by whoever owned the repository. Users could not see the full permission set of a workspace in one place.

## Decision

1. The workspace config (`~/.config/zero/config.yaml`, or `drop-ins` under `workspaces.d/`) is the only source of a workspace's permissions. It holds:
   - `policy.capabilities`: the capabilities, as today.
   - `policy.network.allow`: the egress hosts, as today.
   - `policy.tools`: the forge MCP tools. This replaces the top-level `tools` key.
2. Missing `policy` means the default capabilities and no extra hosts.
3. zero does not read `.zero/policy.yaml`. If a directory has one, zero refuses to start and names the workspace setting to move it to.
4. The same checks apply as before: `gitlab.mr.create` needs `ci.run`, and `network.allow` may not cover the forge host.
5. Breaking change: existing `tools:` keys move under `policy:`. zero names the old key and refuses to start until it is moved.

## Consequences

- One file shows everything a workspace may do.
- A repository can no longer change its own permissions.
- Each workspace must be edited in the config; there is no per-repository override.
