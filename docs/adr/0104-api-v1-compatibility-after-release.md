---
status: proposed
date: 2026-12-30
deciders: Breee
requirements: [Z-INV-1]
---

# 0104. The local API stays on /v1; compatibility rules start at the first release

## Status

Proposed. Until zero's first release, the API has no frozen contract and no `/v2`.

## Context and Problem Statement

ADR 0096 made the local API under `/v1`. #397 asked for a v1 freeze after `up`, approval and removal work from both the CLI and the TUI. The owner decided: there is no `/v2` before zero is released.

## Decision Outcome

Chosen option: "breaking changes are made in place in `/v1`", because nothing outside this repo depends on the API yet, and a second path would only add work.

* Until the first release, a breaking change changes `docs/api/openapi.yaml`, the clients and `internal/zero/api_conformance_test.go` in the same PR.
* From the first release on, the rules below apply and a breaking change goes to `/v2` with its own ADR.

### Breaking (from the first release on)

* Removing or renaming a path, method, field or error code.
* Making an optional request field required, or changing a type or the meaning of a field or value.
* Removing a status code an operation declares.
* Changing the socket path, its mode, or the peer-uid rule (ADR 0096).

Additive changes (a new path, method, optional field, response field or error code) are allowed at any time. Clients ignore unknown response fields.

### Guard

`TestConformanceClientAPI` (`internal/zero/api_conformance_test.go`) calls the live handler for each documented operation and checks: the status is declared in the spec; an error has a code from `Error.code` and a message; a success has the schema's required fields; every declared response is reached. It does not compare with an older spec, so it cannot see a field removed from both spec and code in one change. Review checks that.

### Scope

Local exec only: zero-cp never runs `podman build` or `pull`. The client prepares the image and sends `up` with `imageRef` (ADR 0096). `image_required` asks for it. Other modes are decided when built.

## Consequences

* (+) Breaking changes stay cheap until a release.
* (-) Clients built before the release must follow the spec in the repo.
* (~) The "freeze" in #397 becomes the first-release rule in this ADR.

## Confirmation

`make openapi-check` and `make adr-check` pass. The conformance test runs in CI.

## More Information

ADR 0096 (local API, addendum, scope). #397 (parent). #401 (its PROOF is the gate for the TUI and CLI work, not for a freeze).
