---
status: proposed
date: 2026-12-27
deciders: bree
requirements: [Z-OS-3, Z-INV-1]
---

# 0084 — the zero API is local and described by OpenAPI

## Context

A web UI and other services will consume zero. Today the only interfaces are
the CLI, the terminal screen and the read-only `zero ui` page. The CLI and
screen call Go functions directly, so nothing else can reuse them.

## Decision

1. The API contract is `docs/api/openapi.yaml` (OpenAPI 3.1). It is a draft
   until a server implements it; operations not built yet are marked
   `x-draft`.
2. Resources follow the existing concepts: workspaces (name-addressed; the
   internal IDs of ADR 0077 stay hidden), policy (ADR 0082), sandboxes per
   workspace, and health (`doctor`). No resource exists that the code does not
   have, except those marked `x-draft`.
3. One error shape everywhere: `code` (stable, snake_case), `message` (human,
   names the next command), `field` (or null).
4. **Trust boundary: local only.** The API listens on a local Unix socket or
   on 127.0.0.1. Only the local user can reach it; no API token in this draft.
5. **Remote later** needs a bearer token. It follows ADR 0075/0076: zero issues
   and revokes only tokens it minted for this user and machine, and never
   accepts an administrator's token as its own.
6. No response contains a secret: no token values, provider keys or credential
   file content. Access is reported as states only.

## Consequences

- The web UI and other services can be written against one contract.
- Local-only means no login screen now; anyone who can open the socket is the user.
- Moving beyond loopback requires a new ADR for the token and transport.
- Open: the socket path, whether `up` gets an operation resource for long starts, and approval flow for wider policies.
