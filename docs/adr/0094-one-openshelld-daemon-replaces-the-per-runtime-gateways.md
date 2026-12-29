---
status: proposed
date: 2026-12-29
deciders: bree
requirements: [Z-OS-3, Z-INV-1]
---

# 0094 — One openshelld daemon replaces the per-runtime OpenShell gateways

Supersedes the gateway part of 0073 and the "uniget only ships the CLI" fact. Amends 0073 decision 3 (the gateway table) and 0081 (the VM gateway as a separate unit). Evidence: `pocs/55-openshelld/`.

## Context

zero runs one `openshell-gateway` per runtime (0073, fixed names and ports: `openshell` 17670 podman, `openshell-docker` 17672, `openshell-docker-root` 17673, `openshell-vm` 17671), each with its own TOML, unit and a `openshell-driver-{podman,docker,vm}` binary found in `driver_dir` (`internal/setup/setup.go`, `Drivers`, `driverDir`). OpenShell 0.1.12 is the floor and the tested version.

OpenShell 0.1.13 moved Linux packaging to `ai-openshell/packages` and folded the drivers into one daemon. The 0.1.15-pre.5 prerelease `openshell_amd64.deb` (PoC 55) installs `/usr/bin/openshell`, `/usr/bin/openshelld`, `/usr/lib/openshell/{openshell-sandbox,vm-kernel}`, `/etc/openshell/gateway.toml` and a user unit `openshelld.service`. There are no separate driver binaries. The daemon is user-scoped and listens on 127.0.0.1:17670. Podman, docker and vm drivers are compiled in and selected by config or `--compute-driver`.

Facts that changed since 0073:

- uniget's `openshell` package is not the CLI only, and the Linux distribution is the `ai-openshell/packages` deb/rpm. Stable 0.1.14 is the latest core release; the packages repo has only prereleases so far (v0.1.15-pre.5).
- Running one gateway per runtime is no longer how upstream ships OpenShell. Each extra gateway is a separate process and a separate port that zero must keep in step with the daemon's own config.

## Decision

1. **One `openshelld` user daemon per host user** serves every runtime zero selects. zero stops generating per-runtime gateway units and TOML. The runtimes map to driver tables in the daemon's config (`[openshell.drivers.<name>]`, drop-ins in `~/.config/openshell/gateway.d/*.toml`, `version = 2`).
2. **The minimum OpenShell is the first stable release that ships the integrated package, 0.1.14.** No second code path for 0.1.12 (breaking is accepted). `openshell --version` and `openshelld --version` must match.
3. **Gateway identity.** The CLI registers the daemon as one gateway (`--local`, mTLS under `~/.local/state/openshell/tls`). Sandbox state keeps its gateway name; the per-runtime names collapse to one name.
4. **The VM runtime is a driver in the same daemon.** It needs `/dev/kvm` and `kernel_path` (packaged `vm-kernel`). It is no longer a separate `openshell-gateway-vm` unit.
5. **Selection is a config fact, not a binary search.** zero detects `openshelld`, checks its version, and writes drop-ins for the runtimes the user chose. `Drivers` and `driverDir` are removed; `MissingDrivers` is replaced by a config preflight (`openshelld config preflight`).

## Consequences

- Installs on 0.1.12 are not supported. The migration tool `openshell-migrate` (shipped in the package) moves a user from `openshell-gateway.service`.
- Stable 0.1.14 is required before the ADR is accepted; PoC 55 is on the 0.1.15-pre.5 prerelease. Accept after a stable build is tested.
- Docker needs group access to the socket or a rootless docker. PoC 55 found `/var/run/docker.sock` is `root:docker`, so a non-root user cannot drive the docker driver without the group; this is unverified past that point.
- VM sandboxes are unverified on this host (no `/dev/kvm`).
- The implementation (install.sh, setup.go, doctor, tests) is tracked by #247 and has not landed. Until it does, zero on 0.1.12 keeps its current behaviour.

## Considered Options

* Keep one gateway per runtime with the old driver binaries (blocked: no release ships them after 0.1.12).
* Wrap each driver as a separate `openshell-gateway` by hand (fragile, and not how upstream ships).
* One integrated `openshelld` daemon with drivers selected by config (chosen).
