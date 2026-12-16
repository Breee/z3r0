---
status: proposed
date: 2026-12-16
deciders: bree
requirements: [Z-INV-1, Z-INV-4]
---

# 0076 — Administrator logins: zero offers its own fine-grained token; it touches only exact recorded token names

Amends ADR 0075 rules 1 and 3. Proposed until PoC 49 (#236) shows points 2 and 3 below hold on GitLab.

## Context

ADR 0075 rule 1 refuses every GitLab administrator login. Users who only have an administrator account cannot use zero at all, and many self-managed instances run with Admin Mode off, so every token or OAuth login of that account carries all admin rights.

ADR 0075 rule 3 decides "this machine's token" by the name suffix `@<hostname>/<machine-id>`. Neither part is secret: a copied, synced, cloned or edited state gives two machines the same suffix, and each sweeps the other's live tokens (P39).

GitLab fine-grained personal access tokens (GA 19.2) authorise every request twice: the token's permission for that operation and boundary, and the owner's own right. The "Personal Access Token" resource has Create, Read, Revoke and Rotate on the User boundary (`/user/personal_access_tokens`, `/personal_access_tokens[/:id|/self]`, `/personal_access_tokens/self/rotate`); acting for other users is the Instance boundary. Sources in #236.

## Decision

1. **Detect admin rights.** Before any token management zero calls `GET /user`; `is_admin: true` means the login may carry admin rights.
2. **Offer zero's own limited token.** In a terminal zero warns that the login is an ADMINISTRATOR login and offers three choices: create a limited token for zero (recommended), use the administrator login anyway, cancel. Without a terminal zero refuses with one line naming `zero up` in a terminal.
3. **The limited token.** Minted once through the admin login with `POST /user/personal_access_tokens`, fine-grained, `user` access (own user, own tokens) plus the project reads zero needs on `all_memberships`; never `instance`. Expiry 7 days.
4. **Self-check, fail closed.** With the new token: `GET /personal_access_tokens` lists only the signed-in user's tokens; `GET /personal_access_tokens/self` shows no `instance` access and the recorded name; another user's token id is refused. Any check fails: zero revokes the new token and uses nothing.
5. **Where it lives.** Only in the OS keyring (G5). zero runs glab with it in `GITLAB_TOKEN`; glab stays the only path to GitLab (G2). The user's glab login is not changed.
6. **Auto-rotation.** `POST /personal_access_tokens/self/rotate` with the token itself, when less than 2 days are left, by `zero-cp` and at `zero up`. Order: rotate, store, check `GET /user`, then forget the old one. A new token that cannot be stored is revoked. An expired token, or a token family GitLab revoked for reuse, is never replaced silently: the next interactive `zero` shows the offer of rule 2 again.
7. **Administrator login anyway.** Needs a second confirmation that names it; recorded as `auth.<host>.admin_login: allowed` in the user config with a comment; every `zero up`, `zero ls` and `zero doctor` warns while it is set.
8. **Names with a random part.** Every token zero creates is named `zero-<workspace>@<hostname>/<machine-id>/<nonce>` (sandbox) or `zero@<hostname>/<machine-id>/<nonce>` (zero's own); `<nonce>` is 128 bits from `crypto/rand`, new per mint and per rotation. zero records the exact name before the mint and the id after it.
9. **Touch only exact recorded names.** zero revokes or rotates a token only if its owner is the signed-in user, its name equals a recorded name byte for byte, and, where an id was recorded, its id equals it. A half-way mint (name recorded, id not) is resolved only if exactly one active token of the user carries that name. No pattern or suffix decides anything; hostname and machine id are for people to read.
10. **Orphans.** The sweep revokes only exact recorded half-way names. Tokens that look like zero's but are recorded nowhere here are shown in `zero ls` as display only, with their expiry, and never revoked. Names from before this ADR are left to expire.

## Consequences

- An administrator can use zero without a second account or an instance setting change; the admin login is used once, to create a token for their own account.
- zero needs the keyring from `zero-cp`; where none exists, the fallback is decided in #235 / #236 research.
- Revoke and rotate cost a `GET` before each action (as ADR 0075).
- A tampered or lost state can make zero forget a token (it then expires); it cannot make zero touch a token it did not create.
- Replaces ADR 0075 rule 1 (refusal) by rules 1–7 here, and rule 3 (suffix match) by rules 8–10.
