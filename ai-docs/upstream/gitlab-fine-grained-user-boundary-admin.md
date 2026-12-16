# GitLab: let a fine-grained token's creator choose whether it reaches only their own tokens or other users' too

Target: https://gitlab.com/gitlab-org/gitlab/-/issues (feature proposal; not filed). Caveat C70, zero #236.

## Problem to solve

When an administrator creates a fine-grained personal access token with Personal Access Token permissions (`read_personal_access_token`, `revoke_personal_access_token`, `rotate_personal_access_token`), they cannot choose what the token reaches. While instance Admin Mode is off, the token always reaches **every user's** tokens, because the routes check only the token's permission and boundary type, and the owner's `can_admin_all_resources?` decides the rest.

Both needs are legitimate:
- **Own tokens only**: a developer tool that manages the tokens it created for its user (our case: a sandbox tool that mints, rotates and revokes short-lived tokens). It must not be able to touch a colleague's token, even through a bug.
- **Other users' tokens too**: admin automation, e.g. revoking leaked tokens or cleaning up expired ones across the instance.

Today the second is the only behaviour for an administrator, and nothing on the token says which reach it has, so a tool cannot even check it.

## Proposal

1. **A choice at creation** for permissions that can act on other users' resources: *own resources only* or *other users' too*. Default: own resources only (least privilege, as fine-grained tokens intend).
2. **The choice is part of the grant and visible**: shown in the UI and returned in `granular_scopes` by `GET /personal_access_tokens/self` and `/:id`, so a tool can verify before it uses a token.
3. **Enforced on every route** of the resource: list (`GET /personal_access_tokens` filters to the owner), read, revoke, rotate. "Other users' too" stays available only to administrators.

The model already has a place for this: acting for another user is the Instance boundary for creating tokens (`POST /users/:user_id/personal_access_tokens` refuses a User-boundary token with 403), but not for listing, reading, revoking or rotating them.

## Steps to reproduce

1. As an administrator (Admin Mode off), create a fine-grained token: `{"access":"user","permissions":["read_personal_access_token"]}`.
2. `GET /api/v4/personal_access_tokens?state=active` with it.
3. `GET /api/v4/personal_access_tokens/<id of another user's token>` with it.
4. `POST /api/v4/users/<own id>/personal_access_tokens` with it.

## What is the current behavior?

2 returns the tokens of every owner the administrator's own login sees. 3 returns 200 with the other user's token. 4 is refused (403). By the code, `DELETE /personal_access_tokens/:id` would revoke another user's token (not sent). `GET /personal_access_tokens/self` shows `access: user` and nothing about the reach.

## What is the expected behavior?

The creator chose the reach; the token behaves accordingly and shows it. With *own resources only*: 2 lists only the owner's tokens, 3 is refused.

## Relevant source

- `lib/api/personal_access_tokens.rb`: `route_setting :authorization, permissions: :read_personal_access_token, boundary_type: :user` on `GET /`, `GET /:id`; the same for revoke and rotate.
- `lib/api/helpers/personal_access_tokens_helpers.rb` `finder_params`: `if current_user.can_admin_all_resources?` → all users.
- Docs: "Both of the following must be true: the token has a permission for the operation … You, as the token owner, can perform that operation." (https://docs.gitlab.com/auth/tokens/fine_grained_access_tokens/)

## Versions

GitLab 19.6.4-ee (self-managed), Admin Mode off, 2026-12-16. Not tested with Admin Mode on. Repro: zero `pocs/49-admin-limited-token/run.py`.
