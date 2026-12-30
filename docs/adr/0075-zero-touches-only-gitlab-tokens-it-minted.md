---
status: accepted (rules 1 and 3 amended by ADR 0076)
date: 2026-12-16
deciders: bree
requirements: [Z-INV-1, Z-INV-4]
---

# 0075 — zero touches only GitLab tokens it minted itself

## Context

zero mints, renews and revokes GitLab personal access tokens through the user's glab login, and zero-cp sweeps "orphan" tokens. GitLab lets an administrator list and revoke every user's tokens (API docs). With an administrator login zero listed over a thousand tokens of other users on a self-managed instance (#232); its sweep matched names `zero-<workspace>@<hostname>`, which another person's zero on a machine with the same hostname also uses. The same holds for the user's own second machine with the same hostname. `Revoke(id)` deleted whatever id it was given.

The user decided on 2026-12-16: zero must not touch any token of any user that zero did not mint for this user on this machine; as secure as possible.

PoC 48: for a non-administrator, GitLab returns owner, exact name and `active` per token and refuses another user's token without details.

## Decision

1. **No administrator logins.** *Amended by ADR 0076 rule 1: zero no longer refuses an administrator login; it warns and recommends Admin Mode (rule 2).* zero refuses to mint, list or revoke through a glab login whose `GET /user` says `is_admin: true`. Then GitLab itself refuses every other user's token; zero's own checks are a second layer. The message names the fix: sign glab in with a normal account for zero.
2. **Check before every revoke.** zero revokes only ids it recorded, and only after `GET /personal_access_tokens/:id` shows the signed-in user as owner and exactly the name zero minted it with. Not found or refused (401/404) or not active: nothing to do, no DELETE. Another owner or another name: refused with an error, no DELETE.
3. **A machine id in the token name.** New tokens are named `zero-<workspace>@<hostname>/<machine id>`; the machine id is random, made once and kept in zero's state. The sandbox records the name before it mints (`token.label`) and every revoke and cleanup of that sandbox uses the recorded name. The orphan sweep only considers names that end in this machine's `@<hostname>/<machine id>`.
4. **Old names.** A sandbox minted before this has no recorded name; its revokes use the old name `zero-<workspace>@<hostname>`, with the owner check of rule 2. The sweep no longer touches old names; such tokens expire on their own (zero mints them for two days).

## Consequences

- A user whose glab login on a host is an administrator cannot use zero's forge part there until glab is signed in with a normal account.
- `ForgeHost.Revoke` takes the expected name; `ForgeHost.Tokens` lists only the signed-in user's own tokens.
- One more GitLab call per revoke (the check).
- The model proxy's key alias keeps its old form (`<sandbox>@<hostname>`); it is not a GitLab token.

## Amendment (2026-12-30)

Rule 4 (old names) is withdrawn. zero no longer derives a token name from a sandbox name: `label()` returns only the name recorded with the token. A token with a recorded id and no recorded name is kept and expires on its own. Guessing a name and revoking by it broke ADR 0076 rule 5 (exact recorded names only). Pre-release state carries no such names, and the first release has no compatibility promise (AGENTS.md).
