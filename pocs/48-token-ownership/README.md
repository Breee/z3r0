# PoC 48 — what GitLab tells zero about a token's owner (#234)

Question: can zero check, before it revokes a token, that the token is the signed-in user's own and has the name zero gave it? What does a non-administrator see of another user's token?

Answer: **yes, 10 PASS** (2026-12-16, gitlab.com, a non-administrator login, glab 1.131.0).

Run: `pocs/48-token-ownership/run.sh` (`HOST=` for another instance). Mints one throwaway token in zero's format (fine-grained, `execute_mcp_tool` only, no project access, expires tomorrow), revokes it at the end. Prints PASS/FAIL only, no ids or names.

## What it shows

- `GET /user` names the signed-in user; `is_admin` is absent for a non-administrator.
- `GET /personal_access_tokens/:id` of the own token gives `user_id` = the signed-in user, the exact `name`, `active: true`.
- Another user's token id: refused (401/404), with no details of the token.
- `DELETE` of the own token works; afterwards `GET` says `active: false` (200, not 401), so a revoke must treat "not active" as done.

## Not shown here

- An administrator login: GitLab's API docs say an administrator can list and revoke every user's tokens; on a self-managed instance `GET /user` returned `is_admin: true` for an administrator (seen 2026-12-16, #232). zero refuses such logins (ADR 0075).
