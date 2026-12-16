---
status: accepted
date: 2026-12-16
deciders: bree
requirements: [Z-INV-1, Z-INV-4]
---

# 0076 — An administrator login is the user's choice; zero touches only its own recorded tokens of the signed-in user

Amends ADR 0075 rules 1 and 3.

## Context

ADR 0075 rule 1 refuses every GitLab administrator login, so a user who only has an administrator account cannot use zero (#236).

PoC 49 (`pocs/49-admin-limited-token/`, caveat C70): while the instance's Admin Mode is off, every login of an administrator reaches every user's tokens, including a fine-grained token limited to the User boundary; GitLab intends it (the token's permission is checked, the owner's rights decide the rest). A limited token of zero's own would therefore not add a wall GitLab enforces.

GitLab's own answer is Admin Mode: with it on, an administrator's login carries admin rights only with the `admin_mode` scope, and glab's OAuth login never asks for it (`internal/oauth2/config.go` of glab: `openid profile read_user write_repository api`).

ADR 0075 rule 3 decides "this machine's token" by the name suffix `@<hostname>/<machine id>`; a copied, synced or edited state gives two machines the same suffix (P39).

## Decision

1. **The login is the user's.** zero uses glab's login as it is. Which rights that login has is the user's choice and responsibility; zero does not refuse an administrator login.
2. **zero says it.** When glab's login on a host has administrator rights right now (`GET /user` says `is_admin`, and `GET /application/settings` answers, i.e. Admin Mode is off or the login carries `admin_mode`), `zero up`, `zero ls` and `zero doctor` warn and recommend Admin Mode. An administrator with Admin Mode on, whose login lacks `admin_mode`, gets no warning: GitLab treats that login as a normal user's.
3. **zero is responsible for the tokens it mints, and works only with the signed-in user's tokens.** Whatever the login could do:
   - mint only through `POST /user/personal_access_tokens` (always for the signed-in user); never `/users/:id/…`, never `sudo`;
   - list only with `user_id=<signed-in user>`, and drop every entry of another owner from the answer;
   - revoke only after `GET /personal_access_tokens/:id` shows the signed-in user as owner and exactly the recorded name (ADR 0075 rule 2).
4. **A random part in every name.** New tokens are named `zero-<workspace>@<hostname>/<machine id>/<nonce>`, `<nonce>` 128 bits from `crypto/rand`, new per mint. zero records the exact name before the mint and the id after it. Hostname and machine id are for people to read; they decide nothing.
5. **Only exact recorded names.** zero acts on a token only if its name equals, byte for byte, a name recorded on this machine: with the recorded id (`forge.id`/`forge.label`, `mcp.id`/`mcp.label`), or, for a mint that stopped before its id was written, the name in `forge.minting` when exactly one of the user's active tokens carries it. No pattern or suffix decides anything.
6. **Orphans.** The sweep (`zero up`, `zero-cp`) revokes a recorded token whose sandbox is gone; the sandbox's own next `zero up` or `zero pause` revokes the token of its stopped mint (rule 5). A recorded name that is not a workspace name is never read as a path. A token that looks like zero's but is recorded nowhere here is shown by `zero ls` with its expiry and left to expire (sandbox tokens live two days).

## Consequences

- An administrator can use zero; with Admin Mode off, zero's checks (rules 3–5) are the only thing between a bug in zero and other users' tokens. The warning says so; Admin Mode removes that risk on GitLab's side.
- One more call per host when the login is an administrator (`GET /application/settings`), for the warning only.
- A lost or edited state can make zero forget a token (it expires); it cannot make zero touch a token it did not record.
- Replaces ADR 0075 rule 1 (refusal) by rules 1–3, rule 3 (suffix match) by rules 4–6.
