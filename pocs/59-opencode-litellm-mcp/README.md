# PoC 59: opencode calls an MCP tool through LiteLLM with a restricted user key

Related: #419 (MCP through LiteLLM), ADR 0098 (PoC C is 57, this is the client side).

Shows the direct path: opencode (v2.6.4) connects to LiteLLM v1.115.0's `/mcp` endpoint with a
key minted by a non-admin user, lists the MCP tools it may see, and calls one. A second tool on
the same server is refused by the proxy.

Run: `pocs/59-opencode-litellm-mcp/run.sh`. Needs docker compose, python3, curl, opencode.
Everything is on loopback in `/dev/shm`: a Python MCP stub (`mcpstub.py`, 2 tools), Postgres
(127.0.0.1:15459), LiteLLM (127.0.0.1:14059). opencode runs with its own XDG home and
`--standalone`, so it never touches the owner's background opencode service. Cleans up on exit.

## Result (run on this machine, RESULT: PASS, 11 checks)

```
PASS proxy answers liveliness
PASS non-admin user key minted
PASS non-admin cannot grant a non-allow_all_keys server (403, not in a team)
PASS non-admin key restricted to poc_read minted
PASS mcp-rest tools/list shows poc_read
PASS restricted key refused poc_secret by the proxy
PASS poc_secret value not in the answer
PASS opencode connected to LiteLLM MCP server litellm
PASS opencode output contains the poc_read result
PASS stub received tools/call poc_read
PASS stub never received tools/call poc_secret
RESULT: PASS
```

## Findings

- **Non-admin keys cannot grant a server that is not `allow_all_keys`.** A user with
  `internal_user` role gets `403 Only globally available (allow_all_keys) MCP servers can be
  assigned` for `poc-stub` (allow_all_keys: false, no team). Adding the user to a team does not
  help. Observed proxy output in this run, v1.115.0:
  `Team member does not have permissions for endpoint: KeyManagementRoutes.KEY_GENERATE` (team
  role `user`), and `Assigning team admins is a premium feature. You must be a LiteLLM Enterprise
  user` (team role `admin`, via `/team/member_add`). Not checked against the docs.
  So the non-admin restriction only works after the proxy admin sets `allow_all_keys: true`
  on the server; the restriction is then per key (`mcp_tool_permissions`). This narrows the
  known fact "non-admin can mint keys with object_permission.mcp_servers".
- **The tool-limited key's `tools/list` did not omit its tool here.** The restricted key
  (`poc_read` only) lists `poc_read` on both `/mcp-rest/tools/list` and `/mcp`, and opencode
  reports the tool. The earlier omission in another test was not reproduced; it is not claimed.
- `opencode mcp list` (and `debug config`) without `--standalone` attach to the background
  service; with `--standalone` the file-config MCP server shows as "No MCP servers configured"
  even though `debug config` loads it, so this PoC proves the server through `opencode run`,
  not `mcp list`. Config key used: `mcp.<name>` with `type: remote`, `url`, `headers`.
- The proxy refuses `poc_secret` with `Tool 'poc_secret' is not allowed for your key/team`.

## Not tested

- **OpenShell path** (sandbox with a placeholder for the key injected into the MCP header, egress
  rule to the LiteLLM address): not run. Needs a sandbox and gateway; out of this PoC's time.
- **zero's relay** (`mcp.servers` in the sandbox opencode config, `internal/zero/guidance.go`):
  not run. The relay's token and URL flow is not exercised here.
- Real model: `opencode run` used the default model of the opencode install; the tool call
  came from that model, and the stub's log is the proof the call reached the server.
