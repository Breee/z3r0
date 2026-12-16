# PoC 49 — an administrator's limited token (#236)

Question: can an administrator give zero a fine-grained token (User boundary only) that GitLab stops from reaching other users' tokens?

Run: `HOST=<gitlab host> python3 run.py` with glab signed in to HOST as an administrator. `perms.py` lists which permission names GitLab accepts. Both create tokens only for the signed-in user's own account (expire tomorrow) and revoke them at the end after an owner and exact-name check. For other users' tokens they only send GETs and print the status. Output: PASS/FAIL and status codes (no counts: they would tell the instance's size); no host, names, ids or values.

## Result (2026-12-16, a self-managed instance, GitLab 19.6.4-ee, Admin Mode off, glab OAuth login of an administrator)

`perms.py`: accepted `read_user`, `create_personal_access_token`, `read_personal_access_token`, `revoke_personal_access_token`, `rotate_personal_access_token` (access `user`); `read_project`, `read_protected_branch`, `read_variable` (access `all_memberships`). Refused: `read_ci_variable`, `read_project_variable`.

`run.py`:

```
PASS glab login is an administrator (the case under test)
PASS baseline: the admin login lists other users' tokens
PASS 1 minted the limited token for the own account
FAIL 2 limited token lists only own tokens (status 200; owners seen: as many owners as the admin login)
FAIL 2b filtering by another user's id gives none of theirs (status 200; theirs returned: True)
FAIL 3 another user's token id: refused (status 200)
PASS 4 /self: status 200, access ['all_memberships', 'user'], name is the recorded one: True
PASS 5a GET /user with it (status 200)
PASS 5b project: status 200
PASS 5b protected branches: status 200
PASS 5b variables: status 403 (403 = role too low for this project, not the token)
PASS 6a it mints a user-boundary token for the own account (status 201)
PASS 6b it cannot mint an instance-boundary token (status 403)
PASS 6c it cannot use the admin endpoint /users/:id/personal_access_tokens, even for itself (status 403)
PASS 9 GITLAB_TOKEN=<token> glab api uses the token (the stored OAuth login gets 400 on /self)
PASS 7 self-rotate: old token 401, new token 200, grant kept: True, name kept: True
PASS cleanup: revoked a token of this run
PASS cleanup: revoked a token of this run
fails: 3
```

## What it shows

- **The User boundary does not mean "own user" for an administrator.** The limited token lists and reads every user's tokens (2, 2b, 3). By GitLab's source this is intended: the routes in `lib/api/personal_access_tokens.rb` ask the token only for `read_personal_access_token` / `revoke_personal_access_token` with `boundary_type: :user`; which tokens are returned or may be revoked is the owner's right (`current_user.can_admin_all_resources?` in `lib/api/helpers/personal_access_tokens_helpers.rb`, and "Administrators can revoke tokens for any user" in the API docs). Revoke of another user's token was not sent; by the same code it would succeed. Caveat C70.
- **What the limited token does take away** compared with the admin login: minting instance tokens (6b) and the admin token endpoints (6c), and every API outside its permission list (users, settings, other projects' writes). It keeps: listing, reading, revoking and rotating any user's personal access tokens.
- **Works as planned:** minting through the admin login (1), `/self` shows the grant and name (4), zero's reads (5; variables need Maintainer on the project), self-rotation keeps grant and name and kills the old token (7), glab uses `GITLAB_TOKEN` over the stored login (9).
- **Not tested:** the same with instance Admin Mode on (then `can_admin_all_resources?` is false for a session not in admin mode; whether a fine-grained token counts as such needs an instance with Admin Mode on). Keyring from `zero-cp` (point 9 of #236), left to #235.
