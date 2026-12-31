---
status: proposed
date: 2026-12-30
deciders: Julian Wachter
requirements: []
---

# 0106. Decide the fix for crun below 1.15 failing image builds

Status line above is required: `proposed`, `accepted`, or `superseded by ADR NNNN`.

## Context and Problem Statement

On Ubuntu 24.04 with crun 1.14.1 (apt), the gateway user's podman fails sandbox creation and plain image builds with `crun: unknown version specified`. runc works with the same podman. uniget's `crun` package (latest 1.30.1) ships no `bin/crun`, so the uniget route does not give a working crun (C78, issue #540, uniget-org/tools#32003). The installer does not write `runtime = "runc"` for the service user, so today nothing fixes it except a manual edit.

## Decision Drivers

* The gateway user's podman builds sandbox images; the fix must apply to that user, not only the caller.
* No privilege widening: no new sudo rules, no root-owned files written by zero outside the install path.
* Upstream packaging is outside our control (uniget-org/tools#32003 is open).

## Considered Options

* Pin the service user's OCI runtime to runc (`runtime = "runc"` under `[engine]` in its containers.conf).
* Require crun >= 1.15 (install a newer crun binary for the service user).
* Wait for uniget-org/tools#32003 and keep the current crun.

## Decision Outcome

Chosen option: "pending", because the choice is not made yet. This ADR is proposed for review. Until a decision is accepted, `zero doctor` warns when the service user's crun is below 1.15 and prints the runc fix; the installer is not changed.

### Consequences

* (+) runc pin: works now on the affected host; one line in containers.conf; no new binary.
* (-) runc pin: runc is a different runtime from the one upstream tests with; podman's default changes for that user; the pin only takes effect after the user's podman restarts (C78).
* (+) crun >= 1.15: keeps crun, which is the podman default; matches upstream.
* (-) crun >= 1.15: needs a binary source that works; uniget's package does not ship one today, so zero would have to fetch and verify a release itself.
* (~) Waiting: no change for zero; the problem stays on hosts with crun 1.14.1 until uniget ships a working package.

## Confirmation

What must be proven before accepting an option:

1. The service user's podman on Ubuntu 24.04 with runc builds `FROM docker.io/library/alpine` + `RUN true` and creates a sandbox (the C78 failure case).
2. With crun >= 1.15 installed for the service user, the same build passes, and podman picks it (`podman info` as the service user).
3. The pin or the new binary survives a podman service restart and a reboot.
4. `zero doctor` (run with sudo) reports the service user's runtime and version; the warning clears after the fix.
5. The chosen source (uniget package, or a checksummed upstream release) ships `bin/crun`, or the fix does not depend on it.
6. No installer step needs root beyond what `sudo zero install` already does.

## Pros and Cons of the Options

### Pin runc

* (+) Works now; no new binary to verify.
* (-) Changes the runtime for the service user; not upstream's default.

### Require crun >= 1.15

* (+) Keeps the podman default runtime.
* (-) Needs a verified binary source.

### Wait for uniget

* (+) No change to zero.
* (-) The bug stays; the date of the upstream fix is unknown.

## More Information

* Issue #540; ai-docs/caveats.md C78; ai-docs/upstream/uniget-crun-no-binary.md.
* uniget-org/tools#32003.
* `zero doctor` check: internal/zero/doctor.go (`serviceCrunLine`), internal/doctor/crun.go (`CrunProblem`).
