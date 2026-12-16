# GitLab: a fine-grained token's User boundary should limit an administrator's token to the own user

Target: https://gitlab.com/gitlab-org/gitlab/-/issues (feature proposal; not filed). Caveat C70, zero #236.

## Problem to solve

A GitLab administrator who wants to give a tool a token that manages only their **own** personal access tokens cannot do it while instance Admin Mode is off. A fine-grained token with `access: user` and `read_personal_access_token` / `revoke_personal_access_token` still lists, reads and revokes **every user's** tokens, because the routes check only the token's permission and boundary type, and the owner's `can_admin_all_resources?` decides the rest.

## Steps to reproduce

1. As an administrator (Admin Mode off), create a fine-grained token: `{"access":"user","permissions":["read_personal_access_token"]}`.
2. `GET /api/v4/personal_access_tokens?state=active` with it.
3. `GET /api/v4/personal_access_tokens/<id of another user's token>` with it.

## What is the current behavior?

2 returns tokens of all users (in our run: the same owners as the administrator's own login sees). 3 returns 200 with the token's details. By the same code, `DELETE /personal_access_tokens/:id` would revoke another user's token (not sent).

## What is the expected behavior?

A User-boundary permission covers the token owner's own resources only. Reaching other users' tokens needs the Instance boundary (as `POST /users/:user_id/personal_access_tokens` already does: refused with 403 for this token). Alternatively: a fine-grained token never carries admin rights unless it holds an Instance-boundary permission, like `admin_mode` for legacy tokens.

## Relevant source

- `lib/api/personal_access_tokens.rb`: `route_setting :authorization, permissions: :read_personal_access_token, boundary_type: :user` on `GET /`, `GET /:id`; same for `revoke` and `rotate`.
- `lib/api/helpers/personal_access_tokens_helpers.rb` `finder_params`: `if current_user.can_admin_all_resources?` → all users.
- Docs, fine-grained tokens: "Both of the following must be true: the token has a permission for the operation … You, as the token owner, can perform that operation." (https://docs.gitlab.com/auth/tokens/fine_grained_access_tokens/)

## Versions

GitLab 19.6.4-ee (self-managed), Admin Mode off, 2026-12-16. Repro: zero `pocs/49-admin-limited-token/run.py`.
