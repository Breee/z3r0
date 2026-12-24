---
status: accepted
date: 2026-12-16
---

# 0078 — zero down is the opposite of zero up

## Context

Users type `zero down` after `zero up` (as with `docker compose up/down`); zero answered "unknown command". The command that does the opposite of up was named `pause`.

## Decision

The command is `zero down`: stop the sandbox and revoke its access; files stay; `zero up` continues. `pause` stays accepted as its old name (like `attach` and `code`), shown nowhere. One command, two spellings for compatibility only; no second behaviour (P2).

## Consequences

Help, completion, the workspace screen's teardown and the user guide say `down`. `zero rm` is still the command that deletes.
