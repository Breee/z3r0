---
status: proposed
date: 2026-12-28
deciders: bree
requirements: [Z-INV-4, Z-OS-3]
---

# 0087. MCP servers are owned by zero, per workspace policy

## Context and Problem Statement

A repo's opencode config can name MCP servers, and the sandbox's opencode would start them. Zero has no policy for MCP servers, so the sandbox decides what runs. Issue #297 asks that zero own the server list, that each workspace policy decide what it may use, and that the repo's MCP config never be read or copied. Research notes: `docs/research/mcp-owned-by-zero.md`. Threat rows P42 to P46 in `docs/attack-paths.md`.

## Decision Drivers

* Repository instructions and tool output are untrusted context and never grant authority (Z-INV-4).
* A tool credential stays outside the sandbox (ADR 0084).
* Workspace policy is the one place a human reads what a workspace may use.
* Phase 1 scope in #297: MCP off in the sandbox.

## Considered Options

* A: `policy.mcp` per workspace, https remote servers first.
* B: global server definitions in `~/.config/zero`, referenced by name.
* C: repo `.opencode` MCP config read and offered for approval.
* D: role subset plus LiteLLM key filter.
* E: secrets referenced by env var name only.

## Decision Outcome

Chosen options: A, B (with a clash error), D and E, and C is rejected as an input: the repo's opencode MCP config is never read or copied. Chosen because the workspace policy is the single list a human reads, and a repo file cannot widen it.

Rules:

1. The repo's opencode MCP config is never read or copied into the sandbox. zero reports it as "not approved" in status. (P42)
2. Phase 1: MCP is off in the sandbox. The sandbox never starts an MCP process. Only an external opencode config that the user mounts via `zero config` is honoured.
3. The workspace `policy.mcp` section is the only source for the sandbox's server list. A global definition may fill a name the workspace lists; a name defined both globally and in the workspace is an error (`zero config check` fails). There is no override. (P43)
4. Secrets are referenced by env var name only (`token_env`), never by value. (P44)
5. Roles pick a subset of the workspace's servers. A role cannot add a server. The LiteLLM key gets the intersection; an empty set means `no-mcp-servers`. A role with no entry sees no MCP tool (fail closed). (P45)
6. Transport: remote `https` only in phase 1. stdio servers are not allowed. The question of stdio stays open (see More Information).
7. Repo skills and repo instructions are read-only from the repo and may be used; they are context, not authority (Z-INV-4). (#153)

### Consequences

* (+) The sandbox cannot start an MCP process; `ps` shows none.
* (+) A repo file cannot add or widen a server.
* (+) Each MCP access can be shown in the policy and the audit log.
* (-) Servers that ship only as stdio cannot be used in phase 1.
* (-) Global definitions need a clash check and a place to live (local only or ADR 0049 control plane, open).
* (~) Hostile tool output still reaches the agent (P46, same class as P26); https does not make it trusted.
* (~) Proof is not run: see the PoC list in the PR and on #297.

## Confirmation

* `make adr-check` passes.
* PoCs 1 to 3 in `docs/research/mcp-owned-by-zero.md` section 10 must run before the rules are accepted. They need a live sandbox, LiteLLM and a test MCP server, and were NOT RUN.
* Code review checks that `internal/model/litellm/mcp.go` builds entries from the policy, not from sandbox state, once the policy part exists.

## Pros and Cons of the Options

### A: `policy.mcp` per workspace

* (+) One list, read in the workspace policy.
* (-) A new schema to build and check.

### B: global definitions

* (+) One definition shared by several workspaces.
* (-) Clash rules; sharing scope open.

### C: repo `.opencode` config

* (+) No work for the team.
* (-) A branch can add a process to the sandbox. Rejected.

### D: role subset and key filter

* (+) Least access per role.
* (-) Depends on LiteLLM enforcing per-key `mcp_servers` (PoC 27 pending).

### E: env var name only

* (+) No secret in policy or git.
* (-) No lint yet (P44).

## More Information

* Issue #297 (supersedes its options A to E); research `docs/research/mcp-owned-by-zero.md`.
* Related: ADR 0043 (shared agentgateway), ADR 0046 (GitLab MCP out of sandbox opencode), ADR 0049 (tool lists on LiteLLM key), ADR 0084 (tool providers), ADR 0041 (repo instructions).
* Numbering: main has 0084; open PRs hold 0085 (#326, #287) and 0086 (#332, #287). This ADR takes 0087. Renumber if one of those lands with a different number.
* Open questions: stdio vs https only; global definitions local or via ADR 0049; does LiteLLM pin enforce per-key `mcp_servers` (PoC 27); does opencode load a repo `.opencode/` MCP block today (PoC 1).
