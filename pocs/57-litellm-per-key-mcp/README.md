# PoC 57: LiteLLM with a per-key MCP server list (ADR 0098 PoC C)

Proves that LiteLLM v1.115.0 gives each key its own MCP server list, with
`allow_all_keys: false` on the server, using the kubernetes-mcp-server from PoC 55
(read-only, `view` RBAC, Secret denied).

Run: `pocs/57-litellm-per-key-mcp/run.sh`. Needs docker compose, kubectl context
`kind-stack`, and `kubernetes-mcp-server` on the PATH. Everything runs on loopback:
its own Postgres (127.0.0.1:15432) and its own proxy (127.0.0.1:14000 is not used;
the proxy uses host networking and binds 127.0.0.1:14000). The team LiteLLM on the
cluster is not touched.

Checks: the grant is stored (read via `/key/list`), a granted key lists and calls
the read tool, a key limited to one tool lists only that tool and cannot call a
Secret read, a key with no grant and a `no-mcp-servers` key are refused, the server
is not `allow_all_keys`. The refusals come from the proxy; the kube server's log does not record tool calls, so this PoC does not claim to prove the kube server saw nothing.

Findings (see ADR 0098 Finding 5):
- The grant is stored in `object_permission` and read back by `/key/list?return_full_object=true`.
  `/key/info` and the `/key/generate` response do **not** echo `object_permission` in 1.115.0.
- A key with no grant is refused with `access_denied` ("not allowed to access any MCP servers").
- A tool outside `mcp_tool_permissions` is refused at the proxy with
  "Tool '...' is not allowed for your key/team on server 'kube'".
