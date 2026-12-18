---
status: accepted
date: 2026-12-18
deciders: bree
requirements: [Z-OS-3, Z-INV-1]
---

# 0081 — zero install manages the MicroVM gateway

Amends ADR 0073, which deferred `openshell-vm` to its own issue (#249). ADR 0015's one-driver-per-gateway design stays.

## Context

OpenShell 0.1.12 ships a separate VM driver. `zero up --vm` selects it, but `zero install` set up only container gateways; the separate `scripts/gateway-vm.sh` duplicated installer behaviour. On a terminal, setup asked only on a first install or without flags.

## Decision

1. `sudo zero install` manages `openshell-vm` beside the selected container gateways, with port 17671, its own state and mTLS certificates. The VM driver is opt-in. KVM and the root-owned VM driver are checked before host changes.
2. Only the service user joins group `kvm`, and only while the VM service is selected. Removing the service refuses to strand existing sandboxes.
3. The VM configuration contains only VM-supported driver settings. Container socket, bind-mount and admission settings are not copied into it.
4. Every interactive install asks which sandbox services to set up. Flags or the recorded selection preselect the answer; `--plain` and nonterminal runs do not ask and retain their existing behaviour.
5. Container `runtime:` values stay separate from the installer service list. `zero up --vm` requires the recorded VM service. `zero doctor` checks its driver.
6. The identity part's Docker workload attestation remains container-only, as ADR 0068 already states for VM sandboxes.
7. `scripts/gateway-vm.sh` is superseded by the installer.

## Consequences

- KVM is an optional host prerequisite, not a requirement for container sandboxes.
- A second identical install must leave the services running without a restart.
- A fresh MicroVM workspace and removal of the throwaway sandbox are part of #249's proof.
