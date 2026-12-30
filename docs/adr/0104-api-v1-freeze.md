---
status: proposed
date: 2026-12-30
deciders: Breee
requirements: [Z-INV-1]
---

# 0104. The local API is frozen as v1; after the freeze only additive changes

## Status

Proposed. It takes effect when #401 is proven (the CLI and the TUI run `up`, approval and removal through the API, and the TUI runs no `zero` child). Until then the spec may still change in breaking ways (ADR 0096). This PR must not merge before that.

## Context and Problem Statement

ADR 0096 made the local API: HTTP on the user's Unix socket, contract in `docs/api/openapi.yaml`, routes under `/v1`. Its open point was when the contract is frozen. #397 says: freeze v1 only after `up`, approval and removal work from both the CLI and the TUI. Clients written later (web UI, bot) need a contract that does not move under them.

## Decision Drivers

* A client built on v1 must keep working when zero is updated.
* The freeze must be proven, not assumed (#397 DONE).
* The client check already exists: a client refuses another `apiVersion` (ADR 0096).

## Considered Options

* Freeze `/v1` now, and allow breaking changes only in a new major path `/v2` (chosen).
* Keep the draft open until a later date.
* Freeze, and allow breaking changes in `/v1` when the owner says so.

## Decision Outcome

Chosen option: "freeze `/v1`, breaking changes only in `/v2`", because a path version is the one thing a client can see without reading the spec.

### What counts as breaking (after the freeze)

* Removing or renaming a path, a method, a request or response field, or an error code.
* Making an optional request field required, or changing a field's type or meaning.
* Removing a status code that an operation declares, or changing what an existing status means.
* Changing the meaning of an existing field value (for example an `Operation.state` or a `policy` line).
* Changing the socket path, its mode, or the peer-uid rule (ADR 0096).

### What is allowed (additive)

* A new path, method, optional request field, response field, or error code. Clients must ignore unknown response fields.
* A new `description`, example, or wording that does not change a value.

A breaking change goes to `/v2`, with its own ADR. `/v1` keeps working until `/v2` is in use.

### How the freeze is guarded

`internal/zero/api_conformance_test.go` (`TestConformanceClientAPI`) calls the live handler once for each documented operation and each listed case. For each answer it checks:

* the status is one the spec declares for that operation;
* an error answer is JSON, has a code from the spec's `Error.code` list, and has a message;
* a success answer has the required fields of the schema it names.

It also fails when a declared response is never reached by the suite.

What it does not check: it does not compare with an older copy of the spec, so it does not see a field that was removed from both the spec and the code in the same change. Other tests (`api_spec_test.go`) keep the spec and the routes and Go types in step, but they also compare only with the current tree. A breaking change is caught by review against this ADR, not by a test.

### Scope

Local exec only. Local client, local control plane, local exec: zero-cp never runs `podman build` or `pull`. The client prepares the image and sends `up` with `imageRef` (ADR 0096, scope and addendum). `image_required` is the code that asks for it. Remote exec, remote control plane and the operator are not in v1; they are decided when built.

### Consequences

* (+) A client can be written against v1 with no fear of a silent change.
* (+) The rule is short and checkable in review.
* (-) The conformance test does not catch a removed field by itself; review does.
* (~) The spec's `up` text said tools are not asked yet. The approval code asks for a new tool (ADR 0096 addendum); the text is corrected in this PR.

## Confirmation

* `make openapi-check` (Redocly lint) passes with no warnings.
* `make adr-check` passes.
* The freeze is proven with #401's PROOF: `up`, approval and removal from the CLI and the TUI, and `grep -rn "exec.Command" internal/zero/tuirun.go` shows no child for them.
* Reviewer: each breaking-change rule above is checked against the diff of any later PR that touches `docs/api/openapi.yaml`.

## More Information

* ADR 0096 (local API), addendum "tools and image are part of the approval", and the scope section.
* #397 (parent), #398 to #401 (children). #401 is the gate.
