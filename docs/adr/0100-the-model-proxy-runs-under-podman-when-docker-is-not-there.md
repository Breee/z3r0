---
status: accepted
date: 2026-12-30
deciders: Breee
requirements: [P3, P4, P5, G7, Z-INV-5]
---

# 0100. The model proxy runs under podman when Docker is not there

## Context and Problem Statement

ADR 0051 starts the opt-in parts (the model proxy and its database) with `docker compose`, because the podman on the host does not run container health checks by itself (C58). The compose file keeps `depends_on: condition: service_healthy` for LiteLLM. A machine with podman and no usable Docker therefore cannot start the model proxy at all, so no workspace can use `parts.models`, a provider or a custom endpoint (#445). ADR 0057 names podman as the default container tool for sandboxes; the parts were left out.

## Decision Drivers

* P4: a podman-only user gets the model proxy without a configuration step.
* P3: a root daemon (Docker) should not be needed for a part that holds credentials when a rootless podman can run it.
* Keep the compose file as the one source of truth; ADR 0051 point 4 forbids dropping the health-check dependency to make podman pass.
* Do not claim a fix that changes podman upstream or the host; C58 stays open.

## Considered Options

* A. Keep Docker only; document that podman users need Docker (status quo).
* B. Render a podman variant of the compose file without `depends_on` (drops the health-check dependency; ADR 0051 point 4 forbids it).
* C. Start `models-db` first, run its health check by hand with `podman healthcheck run` until it reports healthy, then start `models`. The compose file is unchanged.

## Decision Outcome

Chosen option: C.

1. `Compose()` order: `ZERO_COMPOSE` when set; else `docker compose` when it runs; else `podman compose` when it runs; else `docker compose` (so the error names it). `ZERO_COMPOSE` still overrides everything.
2. When the compose command is a podman one, `Start` brings the parts up in two steps: (a) `up -d models-db`; (b) zero runs `podman healthcheck run` on that container every 2 s, up to 60 times, until it exits 0; (c) `up -d` for the profile, as today. The same environment (keys, database password) is passed to every step. A timeout fails with the command to check.
3. Docker is unchanged: its health checks run by themselves, and the single `up` stays.
4. `zero doctor` (`AI model service: container tool`) names the compose command it uses, so the user sees which runtime the proxy takes.
5. Sandboxes are not touched (ADR 0057, ADR 0061).

## Consequences

* A podman-only host can use the model proxy and custom endpoints. Its health check is run by zero, not by podman; if podman later runs health checks (C58), step (b) finds the container already healthy and passes.
* Health checks are a readiness gate, not a security control. Under rootless podman the parts run without a root daemon (ADR 0051 consequence on the root daemon no longer applies to these users); the proxy holds the same credentials under either runtime.
* Revisit when C58 is fixed upstream: step (b) can then be dropped.
* Free disk: the LiteLLM image is about 2 GB of layers; a host without that space fails at the pull with the runtime's own error. Not checked up front (follow-up).
