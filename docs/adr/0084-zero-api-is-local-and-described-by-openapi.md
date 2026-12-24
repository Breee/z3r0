---
status: proposed
date: 2026-12-27
deciders: bree
requirements: [Z-OS-3, Z-INV-1]
---

# 0084 — the zero API is described by OpenAPI and is transport-neutral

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
4. **Trust boundary (local): the local user.** Locally the API listens on
   127.0.0.1 (a Unix socket is an option; its path is undecided). Only the
   local user can reach it; no API token in this draft. The paths and schemas
   do not depend on this: directory sources are opaque strings (see Kubernetes
   deployment below).
5. **Remote later** needs a bearer token. It follows ADR 0075/0076: zero issues
   and revokes only tokens it minted for this user and machine, and never
   accepts an administrator's token as its own.
6. No response contains a secret: no token values, provider keys or credential
   file content. Access is reported as states only.

## Consequences

- The web UI and other services can be written against one contract.
- Locally, no login screen; anyone who can reach the loopback port is the user.
- The `bearerAuth` scheme is declared now, so adding auth later changes no path.
- Open: the socket path, whether `up` gets an operation resource for long starts, and approval flow for wider policies.

## Kubernetes deployment

zero will also run on Kubernetes. The contract stays the same; these
differences are declared in the spec per tag (`x-deployment`):

- **Same paths and schemas.** No path, operation or field exists only for one
  deployment. Directory sources are opaque names: a host path locally, a name
  the operator registered on k8s. Clients must not parse them.
- **Auth changes, paths do not.** Locally: no credentials (the empty
  alternative in `security`). On k8s: `bearerAuth` (`components/securitySchemes`),
  validated by a gateway or auth proxy (OIDC, or a ServiceAccount token for
  in-cluster callers). `/health` is unauthenticated for probes. zero still
  applies ADR 0075/0076: it never accepts an administrator's token as its own.
- **Stateful resources need a store, not files.** Workspaces and policy are
  held in a store (database or CRDs) with the server as the only writer.
  Local config-file editing is not the k8s model. Health fixes are human text,
  not shell commands.
- **Sandboxes are created through the Kubernetes API.** Runtime names stay
  (ADR 0061); no k8s-only runtime value is added without an ADR.

Open questions:

1. Scope of a workspace name on k8s: per namespace, per owner, or global?
2. Who registers directory sources (operator, CRD, or user upload) and how
   are they authorised per workspace?
3. The store: which database or CRD set, and who runs migrations?
4. Which OIDC claims map to a zero user, and is there one user per workspace?
5. Is `up` an operation resource on k8s (pod scheduling can be slow)?
6. Which gateway owns TLS and token validation, and does zero trust its headers?
7. Does the k8s deployment expose `/doctor` at all, and which checks apply?
