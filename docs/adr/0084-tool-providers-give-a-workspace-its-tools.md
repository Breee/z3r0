---
status: proposed
date: 2026-12-26
deciders: bree
requirements: [Z-OS-3]
---

# 0084 — tool providers give a workspace its tools

## Context

With the model proxy on (ADR 0055, #164) a workspace's MCP tools go through the proxy. Without it the agent has no MCP tool. ADR 0043 names agentgateway for that case; PoC 15 showed it with SPIRE, which the local version does not run. Issue #178 asks for the tool path without SPIRE and for the sandbox's identity there.

The code already has the seam: `core.ToolProvider` (`internal/core/interfaces.go`) with `Name`, `Grant(ws)` and `Revoke(ws)`. The first provider, `mcpProvider` (`internal/zero/mcpproxy.go`), serves the model proxy path.

## Decision

1. **A workspace gets its tools from a `ToolProvider`.** `Grant` makes the tool access ready and returns the MCP servers to write into the agent's config; `Revoke` takes it away. Providers are named; the name is shown in status.
2. **The tool credential never enters the sandbox.** Only the server name and URL reach the agent's config. The token stays in the provider's host-side environment or state.
3. **A sandbox's identity names its tools.** The identity is per sandbox and per workspace; a tool server accepts a call only from the identity it was granted to. Without SPIRE the identity is the sandbox's own key, held by the host side, not a file the agent can read.
4. **Grants follow the workspace.** A workspace with no tools gets no server; a dropped workspace is revoked. No provider starts a service that no workspace of its kind needs.
5. **Live checks stay open.** Whether agentgateway accepts this identity without SPIRE is a PoC question (#178, PoC 15 follow-up). Until it runs, the path is documented, not claimed.

## Consequences

- Attack paths P40 and P41 cover the grant and the identity; both are reasoning-only until the PoC.
- The guide page `docs/content/docs/providers.md` describes what a user sees.
- A new provider is a new file implementing `ToolProvider`; no change to the sandbox.
- ADR 0043 stays the choice of gateway; this ADR decides the identity and the grant model.
