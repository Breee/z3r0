---
status: accepted
date: 2026-11-28
deciders: bree
requirements: [Z-OS-3]
---

# 0063 — OpenShell 0.1.10; its images come from quay.io/ai-openshell

Decision 1 and 3 (pin and download, upgrade through `sudo zero install`) superseded by 0073: OpenShell is the host's. Decision 2 (the image allowlist) stays.

## Context

zero pins OpenShell (binaries by sha256, caveat C41). The pin was 0.1.8. Since 0.1.10 OpenShell publishes its supervisor and sandbox images to `quay.io/ai-openshell`, and the gateway's default images point there. Under podman, zero's install writes an image allowlist for the `openshell` user (default reject); it did not list that registry.

0.1.10 was tried without sudo, with a throwaway gateway (#191): rootless Docker works (PoC 29, 15 PASS). It fixes neither gVisor (C64, reported as ai-openshell/openshell#6051) nor the stuck sandbox after a gateway stop (C62, NVIDIA/OpenShell#4409 still open).

The user decided on 2026-11-28: "we upgrade".

## Decision

1. zero pins OpenShell 0.1.10 (CLI and gateway, sha256 in `internal/install/install.sh`).
2. The podman image allowlist gains `quay.io/ai-openshell`. Nothing else is added; the default stays reject.
3. The upgrade happens with `sudo zero install`. The gateway restarts once; running sandboxes restart with it.

## Consequences

- The gateway migrates its state on the first start (migration `010` of 0.1.9). Upstream does not describe a way back to 0.1.8.
- One more registry is trusted under podman. It is OpenShell's own.
- C62 still applies: do not run `zero up` while `sudo zero install` restarts the gateway.
- Not shown before the upgrade: podman on 0.1.10, zero's own flow on 0.1.10. They are checked after the install (#191).
