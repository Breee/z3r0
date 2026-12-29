# PoC 56: GitLab MCP with a read-only fine-grained PAT (ADR 0098 PoC B)

Run: `pocs/56-gitlab-mcp-readonly/run.sh`. Needs `~/.config/stack/secrets.env` (admin token, not printed).
The admin token is used only to impersonate the test user and mint a PAT; every check uses the PAT.
Creates a private project and cleans it up, and revokes the impersonation token.

Permissions: the PAT has `execute_mcp_tool` (user boundary) and `read_code`,
`read_merge_request`, `read_project` (all memberships). Names come from GitLab 19.7.0's own
assignable registry (`config/authz/permission_groups`).

Fix found while building it: `personalAccessTokenCreate` returned "Internal server error" because
`permissions` was given the wrong shape. GitLab's log says
"granular scope permissions must be a valid json schema"; the schema requires known assignable
permission names (for example `read_code`, not `READ_CODE`).

## Caveat: cleanup of the throwaway user
On the test GitLab (19.7.0), `DELETE /users/:id?hard_delete=true` returned 204, but the user stayed in state `blocked` (no tokens, no projects). The user is inert, and the PoC cannot remove it through the API. Left for review.
