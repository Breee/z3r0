---
status: proposed
date: 2026-12-29
deciders: bree
requirements: [Z-OS-3, Z-INV-1]
---

# 0094 — One openshelld daemon replaces the per-runtime OpenShell gateways

Supersedes the gateway part of 0073 and the "uniget only ships the CLI" fact. Amends 0073 decision 3 (the gateway table) and 0081 (the VM gateway as a separate unit). Evidence: `pocs/55-openshelld/` and the live run on PR #373 (fresh VM, podman).

## Context

zero ran one `openshell-gateway` per runtime (0073: fixed names and ports `openshell` 17670 podman, `openshell-docker` 17672, `openshell-docker-root` 17673, `openshell-vm` 17671), each with its own TOML, unit and an `openshell-driver-{podman,docker,vm}` binary found in `driver_dir` (`internal/setup/setup.go`, `Drivers`, `driverDir`).

The `ai-openshell/packages` deb of the 0.1.15-pre.5 prerelease (PoC 55) installs `/usr/bin/openshell`, `/usr/bin/openshelld`, `/usr/lib/openshell/{openshell-sandbox,vm-kernel}`, `/etc/openshell/gateway.toml` and a user unit `openshelld.service`. There are no separate driver binaries. The podman, docker and vm drivers are compiled in and selected by config.

Facts that changed since 0073:

- uniget's `openshell` package is not the CLI only, and the Linux distribution is the `ai-openshell/packages` deb/rpm.
- The packages repo carries only prereleases so far. The newest one, 0.1.15-pre.5, is what the live run used. Stable 0.1.14 is not published yet.
- Running one gateway per runtime is not how the packaged daemon is shipped. Each extra gateway is a process and a port zero must keep in step with the daemon's config.

## Decision

1. **One `openshelld` user daemon per host user** serves every runtime zero selects. zero stops generating per-runtime gateway units and TOML. The runtimes map to driver tables in the daemon's config: the packaged base `/etc/openshell/gateway.toml` plus zero's drop-in `~/.config/openshell/gateway.d/10-zero.toml` (`version = 2` under `[openshell]`).
2. **The minimum OpenShell is `0.1.15-pre.5`**, the prerelease zero was tested against (`setup.MinVersion` and `setup.TestedVersion`). The version floor moves to the first stable release once it is published and tested; that is a separate change. There is no second code path for older versions (breaking changes are accepted). `openshell --version` and `openshelld --version` must match.
3. **Gateway identity.** The CLI registers the daemon as one gateway, `openshell` (`--local`, mTLS under `~/.local/state/openshell/tls`). The per-runtime names collapse to one name.
4. **The VM runtime is a driver in the same daemon.** It needs `/dev/kvm` and the packaged `vm-kernel`. It is no longer a separate `openshell-gateway-vm` unit. Not verified on this host (no `/dev/kvm`).
5. **Selection is a config fact, not a binary search.** zero checks that `openshell` and `openshelld` answer, that they match, and that `openshelld` is root-owned. `Drivers` and `driverDir` are removed.
6. **The input bind mount (narrowest settings, per driver).** zero hands each sandbox its read-only input as a bind mount sent with `--driver-config-json`. The daemon refused it for three reasons, each reported by the daemon. zero sets exactly these, and only on the podman driver when podman is selected (`PODMAN_CFG` in `install.sh`):
   - `[openshell.drivers.podman] allow_driver_config = true` — needed to accept `--driver-config-json`.
   - `[openshell.drivers.podman] enable_bind_mounts = true` — needed for any podman bind mount.
   - `[openshell.drivers.podman.resource_admission] enabled = false` — admission is on by default and then requires a trusted label resolver ("no trusted label resolver"). zero runs none, so admission is off for the podman driver. The narrower alternative, a resolver, would need a trust source zero does not have. A gateway-wide switch was rejected: it would change the other drivers.

   The three settings change what the daemon accepts from zero's own requests only. They do not widen the sandbox filesystem beyond the one read-only input directory. Verified: `/tmp/zero-input` is `ro` inside the sandbox and a write is refused.

## Consequences

- Installs on 0.1.12 are not supported. A 0.1.12 install is refused by the version check, not by a compatibility shim. The migration tool `openshell-migrate` (shipped in the package) is not run by zero; moving a user from `openshell-gateway.service` is manual and untested.
- Sandboxes created on the old per-runtime gateways (`openshell-docker`, `openshell-docker-root`, `openshell-vm`, and the podman gateway) are not migrated. Their gateway names are gone from zero's config, so `zero ls` shows them as unreachable until they are removed (`zero rm` on the old install) or recreated. Upgrade handling is not implemented.
- Docker needs group access to the socket or a rootless docker. PoC 55 found `/var/run/docker.sock` is `root:docker`, so a non-root user cannot drive the docker driver without the group. Not verified past that point.
- The doctor checks the daemon's process name (`openshelld`) and that the sandbox service runs as the system user. The 0081 root-ownership check for the VM driver is not re-checked in this change.

## Not verified

- The docker and vm drivers on this daemon (no `/dev/kvm` in the VM; docker socket needs the group).
- Stable 0.1.14, or any release after 0.1.15-pre.5.
- The `openshell-migrate` path and the upgrade of existing sandboxes from the per-runtime gateways.
- The `/run/user/.../os-s` token location claimed for the old gateway; not checked against the daemon.
- `zero doctor` on the model sign-in check needs `opencode` installed; not exercised on the VM.

## Considered Options

* Keep one gateway per runtime with the old driver binaries (blocked: no release ships them after 0.1.12).
* Wrap each driver as a separate `openshell-gateway` by hand (fragile, not how the package ships).
* One integrated `openshelld` daemon with drivers selected by config (chosen).
* A trusted label resolver instead of `resource_admission.enabled = false` (rejected: needs a trust source zero does not have).
