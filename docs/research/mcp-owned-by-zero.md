# MCP servers owned by zero per workspace (research, #297)

Status: research notes. No code, no ADR yet. Option letters refer to the issue body.

## 1. Current state (main at ae4937c)

| Where | What it does |
|---|---|
| `internal/model/litellm/mcp.go:17-18` | `MCPEntry{Name, URL, Env, Token}`: one MCP server per sandbox, token in env |
| `internal/model/litellm/mcp.go:39-52` | `validMCPURL`: https-style host only, no query/fragment; token regex |
| `internal/model/litellm/mcp.go:55-69` | `MCPEntries()` builds entries from sandbox state `mcp.url` / `mcp.token` |
| `internal/model/litellm/mcp.go:75-84` | `MCPConfig()` writes LiteLLM `mcp_servers` with `transport: "http"`, `auth_type: bearer_token`, `auth_value: os.environ/<ENV>` |
| `internal/model/litellm/mcp.go:88-94` | `MCPEnv()` writes the token file (`mcp.env`, 0600 at `litellm.go:217`) |
| `internal/model/litellm/litellm.go:130` | `require_key_mcp_access_defined: true` in proxy config |
| `internal/model/litellm/litellm.go:285` | key without tools gets `mcp_servers: ["no-mcp-servers"]` |
| `internal/zero/mcpproxy.go:23-25` | `mcpProvider`, `Name()` = `litellm`; the only `core.ToolProvider` (ADR 0084) |
| `internal/forge/gitlab/gitlab.go:106` | `ToolURL()` = `https://<forge host>/api/v4/mcp` (one URL, all projects) |
| `internal/forge/gitlab/gitlab.go:308` | GitLab permission `execute_mcp_tool` |
| `internal/agent/opencode/opencode.go:9` | sandbox opencode config path `$HOME/.config/opencode/opencode.json` |
| `internal/zero/guidance.go:73-76` | zero reports an opencode config it did not write; it does not read repo MCP config (checked only for these lines) |
| ADR 0043 | MCP via shared agentgateway; GitLab endpoint; `tools` per workspace; no LiteLLM |
| ADR 0046 (point 6) | GitLab MCP removed from sandbox opencode config |
| ADR 0049 (amend. #172) | tool lists go on the LiteLLM key when proxy is on |
| `docs/scenarios/mcp-gateway-identity.md` | PoC 14 (k8s), 15 (GitLab) evidence; M3 open for k8s |
| `pocs/14-k8s-mcp`, `pocs/15-gitlab-mcp`, `pocs/22`, `pocs/27` | evidence for gateway and LiteLLM key scoping |
| `docs/attack-paths.md` P27, P28, P26, P41 | repo-config MCP poisoning and supply chain rows |

Gap: no `policy.mcp` section exists; no per-workspace MCP list in the policy; a repo's `.opencode/` MCP block is not checked (P28 says so).

## 2. Upstream MCP spec (fetched 2026, spec 2025-11-25)

Verified from modelcontextprotocol.io/specification/2025-11-25/basic/transports:
- Two standard transports: stdio and Streamable HTTP. Clients SHOULD support stdio whenever possible.
- stdio: client launches the server as a subprocess.
- Streamable HTTP: one endpoint for POST and GET; `Origin` validation (DNS rebinding); servers SHOULD bind to localhost when local; SHOULD authenticate.
- Sessions via `MCP-Session-Id`; `MCP-Protocol-Version` header required.

Implications for "https remote only":
- A remote https server avoids local process start in the sandbox (no `ps` surface).
- Remote servers still return tool descriptions and results that the agent reads (P26, P15): https does not make content trusted.
- Some servers ship stdio only; https-only drops them. Unverified: how many popular servers are stdio-only.
- Auth is not defined by the transport spec in this fetch (authorization spec not read: unverified).

## 3. Options for `policy.mcp` (per workspace)

Option A (preferred for phase 1): workspace policy lists servers; https only.

```yaml
# workspace policy (sketch, not a schema)
policy:
  mcp:
    servers:
      - name: gitlab            # unique within the workspace
        transport: streamable-http
        url: https://gitlab.example.com/api/v4/mcp   # https only, no query
        token_env: ZERO_MCP_GITLAB_TOKEN             # env var name, never the value
        tools: [read_issue, list_mr]                  # allowlist; empty = none
    roles:
      developer: [gitlab]        # subset of servers above
      reviewer: [gitlab]
    default: deny                # not listed = not allowed
```

- Option B (global definitions in `~/.config/zero`): `servers_ref: global/<name>`; clash with a workspace name = error at `zero config check`. Open: local only vs ADR 0049 control plane.
- Option C (repo `.opencode` MCP config): never read or copied; reported as "not approved" in status. Matches P27/P28.
- Option D (role subset + LiteLLM key filter): key gets `mcp_servers: [<role subset>]`, else `no-mcp-servers`.
- Option E (secrets): env var name only; the value stays in zero-cp / LiteLLM env file.

## 4. Precedence

1. Repo config: ignored for MCP (C).
2. Workspace `policy.mcp` (A) is the only source for the sandbox's list.
3. Global definitions (B) fill names referenced by the workspace; a workspace name that exists globally is an error (not override).
4. Role (D) narrows; a role cannot add a server the workspace does not list.
5. LiteLLM key: intersection of role list and policy list; empty = `no-mcp-servers`.

## 5. Role visibility

- Role lists appear in `zero -w NAME workspace inspect` and in the policy file only.
- A role with no MCP entry sees no MCP tools (fail closed).
- Unverified: whether LiteLLM enforces `mcp_servers` per key in the pinned version (PoC 27 covers this).

## 6. LiteLLM filter

- Source: `MCPEntries()` (`mcp.go:55`) builds from sandbox state, not from policy. Proposed: build from policy, then filter per key.
- Keep `require_key_mcp_access_defined: true` (`litellm.go:130`).

## 7. Threat rows (proposed, for docs/attack-paths.md)

Main's last P-id is P41 (checked with grep at ae4937c); next free is P42.

| Proposed | Threat | Vector | Current control | Gap |
|---|---|---|---|---|
| P42 | Repo injects an MCP server | `.opencode/` MCP block on a branch | P27 (ADR 0041) | zero does not read it; sandbox opencode still may start it if the repo file is loaded (unverified) |
| P43 | Global definition shadows workspace server | same name in global and workspace | none | needs clash error (option B) |
| P44 | Secret value in policy file | token pasted into `policy.mcp` | env var name only (option E) | no lint yet |
| P45 | Role widens MCP access | role lists a server not in policy | fail closed (proposed) | not built |
| P46 | Remote MCP returns hostile tool descriptions | https server, tool list | P26 | https does not help |

## 8. Open questions (count: 6)

1. stdio vs https only? (issue open question)
2. Global definitions: local only or via ADR 0049 control plane?
3. ADR number: main has up to 0084 (issue says 0083 in its text; check). PR #287 draft is 0085.
4. Does LiteLLM pinned version enforce per-key `mcp_servers`? (PoC 27)
5. Does opencode in the sandbox load a repo `.opencode/` MCP block today? (needs PoC 1)
6. Are secrets referenced in the LiteLLM env file acceptable for the policy path?

## 9. Unverified

- Spec auth details (not read), popular stdio-only server count, LiteLLM per-key enforcement, the exact opencode repo-config behaviour, issue text says ADR 0083 is highest but main has 0084.

## 10. PoC plan (none run)

1. **Repo MCP block is not loaded or copied.** In a test workspace, commit `.opencode/opencode.json` naming an MCP server. Run `zero up`, then `zero sandbox exec <ws> -- ps -ef | grep -i mcp` and `ls ~/.config/opencode/`. Expected: no MCP process; no copied repo file; status line reports the repo block as not approved.
2. **Global and workspace name clash fails.** Put `gitlab` in `~/.config/zero` and in the workspace policy, run `zero config check`. Expected: non-zero exit with a clash error naming `gitlab`; no sandbox started.
3. **LiteLLM key sees only the role subset.** Two roles, each with a different `mcp` list. Create a key per role, call the proxy's key info / MCP list endpoint. Expected: the list equals the role's subset of the policy; a tool outside the list is refused with 4xx; the audit log entry names the policy entry matched.

## 11. PoC plan references

Commands are placeholders until the CLI for `policy.mcp` exists; they are NOT yet checked against the current `zero` command set; verify before running.

## 12. Reading and grep (for reviewers)

```
sed -n 1,40p docs/research/mcp-owned-by-zero.md
grep -n '^| P4[2-6]' docs/research/mcp-owned-by-zero.md
grep -n '^| <a id\|^| P' docs/attack-paths.md | tail -5
```
