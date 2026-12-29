# Independent MCP threat review (#153, blocked on #297)

Status: review, no implementation. Reviewed against origin/main f67dc4a.
Inputs: #153 (Phase 1 scope), #297 (MCP servers owned by zero), ADR 0087 (proposed), threat rows P42 to P46 in `docs/attack-paths.md`, research `docs/research/mcp-owned-by-zero.md`.

Reviewer note: this review was done by an AI subagent of the issue owner, not by a second human. It re-read the code and did not reuse the ADR's claims without checking them.

## 1. Phase 1 scope from #153, checked one by one

| # | Phase 1 requirement | Verdict | Evidence |
|---|---|---|---|
| 1 | Repo skills and instructions read-only from the repo | Holds | ADR 0041, ADR 0087 rule 7; `internal/zero/guidance.go` copies instructions and skills out of the repo |
| 2 | Repo opencode config not copied or read by zero | Holds for zero's own code | No `.opencode` or `opencode.json` read in `internal/` (grep, non-test files). Only the sandbox user config `~/.config/opencode/opencode.json` is written (`internal/agent/opencode/opencode.go:9`) |
| 3 | Repo opencode config not loaded by the sandbox opencode | NOT VERIFIED, and the code points to a gap | `internal/zero/commands.go:635` and `:749` run `cd <checkout> && exec opencode`. ADR 0041 (P27) states opencode loads `opencode.json` (MCP servers) and `.opencode/` from the checkout. zero's code does not disable that. ADR 0087 rule 1 says only "never read or copied" and does not stop opencode from reading it |
| 4 | Only a user-mounted external opencode config honoured | Not built | ADR 0087 rule 2 is a rule; no code path exists for it. The only MCP code in `internal/zero` is the LiteLLM tool proxy for forge tools (`mcpproxy.go`) |
| 5 | MCP off in the sandbox | NOT VERIFIED; depends on row 3 | zero writes no MCP block into the user config. A repo `opencode.json` `mcp` block would still start a server if opencode loads it. The claim "`ps` shows no MCP process" (ADR 0087 consequences) is untested |

Verdict on Phase 1 scope: **not accepted yet**. Rule 2 of ADR 0087 is a statement of intent. The sandbox can still start a repo-named MCP process through opencode's own project config (P42). This is the one finding that changes the ADR.

## 2. Threat rows P42 to P46

| Row | Review result |
|---|---|
| P42 repo injects an MCP server | Gap is real. The ADR's mitigation is only "zero does not read it". Needs either (a) the sandbox opencode run with project config disabled (whether the pinned opencode has such a flag or env var was not checked; no live run), or (b) a refusal to run a repo whose config names MCP servers. Keep open |
| P43 global vs workspace name clash | Mitigation (rule 3, clash is an error) is sound. Not built. Local vs ADR 0049 control plane is a design choice, not a threat gap |
| P44 token value in policy | Rule 4 (env var name) is sound. No lint. Low severity; acceptable as open until the policy schema exists |
| P45 role widens MCP access | Rule 5 (role subset, fail closed, LiteLLM key intersection) is sound in principle. Depends on LiteLLM enforcing per-key `mcp_servers` (PoC 27), not verified |
| P46 hostile tool output from remote https MCP | Same class as P26. https does not make tool output trusted. No MCP-specific control. Accept as open; controls are context hygiene under Z-INV-4 |

ADR 0087 rule 6 (remote https only, no stdio) removes the local process path, but not P42: opencode's project config can name a remote server too.

## 3. What is not verified

1. Whether the pinned opencode loads a project `opencode.json` `mcp` block and starts the server (PoC 1). Decisive for rows 3 and 5.
2. Whether opencode can disable project config. Not searched in the pinned version's source or docs in this review.
3. LiteLLM per-key `mcp_servers` enforcement (PoC 3, PoC 27).
4. The `zero config check` clash error (PoC 2): feature not built.
5. The audit log entry for MCP access: not built.
6. Hugo docs build: not run (no `hugo` in the environment).

## 4. Required changes before ADR 0087 moves from proposed to accepted

1. Rule 1 must say what happens to a repo `opencode.json` `mcp` block and a `.opencode/` MCP entry when opencode runs in the checkout. Options: disable project MCP config in the sandbox opencode (if the pinned version supports it, proven by PoC 1), or refuse to start a repo whose config names a server.
2. Rule 2 needs a test that the sandbox has no MCP process with a repo MCP block present (PoC 1 as in the research note, section 10).
3. P42 stays open until item 1 is proven; its "current control" column should name the opencode behaviour, not only zero's read path.

## 5. Decision

The review does not block the Phase 1 MCP-off decision itself. It blocks calling Phase 1 "MCP off in the sandbox" done, because current controls do not enforce that against a repo-carried opencode config. #153 stays open.
