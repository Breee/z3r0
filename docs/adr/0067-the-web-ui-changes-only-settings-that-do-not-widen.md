---
status: proposed (Superseded by ADR 0082 for policy source)
date: 2026-11-29
deciders: bree
requirements: [Z-INV-1]
---

# 0067 — The web UI changes only settings that do not widen

> Superseded by ADR 0082 for policy source: the workspace config holds the policy, not `.zero/policy.yaml`.

## Context

ADR 0049 names editing in the UI as its fifth step (#165). Today the UI
only reads: every route is GET or HEAD. An edit of
`~/.config/zero/config.yaml` by hand has no approval step; the approval
zero has covers `.zero/policy.yaml` only.

A page in the browser can be driven by another page (request forgery) or
by a name that resolves to 127.0.0.1 (DNS rebinding). The sandbox cannot
reach the UI's port: no rule names it.

PoC 39 shows a localhost page that changes the file: 41 checks pass.
Forged requests are refused, a change keeps comments and key order.

## Decision

1. The UI changes only settings that do not widen what a sandbox can
   reach or do: `current`, `model` (one of the workspace's `models`),
   `instructions`, `skills`.
2. It shows the exact change before it writes.
3. It never approves a widening. `directories`, `tools`, `models`,
   `providers`, `parts`, `runtime` and `provider_keys` are refused, with
   the way to change them: edit the file.
4. A change is accepted only when all of these hold: the Host is the
   UI's own address; Go's `http.CrossOriginProtection` passes; the
   session cookie (HttpOnly, SameSite=Strict) is valid; a token bound to
   the session comes in a header; the request is a POST with a JSON
   body under a size limit; the body names only known keys. Pages carry
   `frame-ancestors 'none'`.
5. The write edits the YAML document in place, checks that the result
   loads, and replaces the file through a temporary file, fsync and
   rename, under a lock on the config. `zero`'s own writes use the same
   path.
6. Stated loss on a change: blank lines, indentation, spacing inside
   `[a, b]` lists and the alignment of line-end comments. Comment text,
   key order and quoting stay.

## Consequences

- The UI stays a view for everything that matters to security; a click
  cannot give an agent more.
- `instructions` and `skills` change what the agent is told, not what it
  can reach.
- Open, not decided here: an approval step for widening edits of
  `config.yaml` made by hand. None exists today.
- Not shown: a real browser, zero's own UI. PoC 39 used curl against a
  small server.
