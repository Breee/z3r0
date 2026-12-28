---
status: accepted
date: 2026-12-14
deciders: bree
requirements: [Z-OS-3, Z-INV-1]
---

# 0073 — OpenShell and SPIRE are external dependencies; host setup is a root-owned declarative file

Supersedes the pin-and-download of 0063. Amends 0061 (a workspace may name a gateway) and 0068 (the identity part can use an external SPIRE server). Workspace files and comment-keeping writes: 0074.

## Context

`sudo zero install` today downloads pinned third-party binaries: OpenShell 0.1.10 (CLI + `openshell-gateway`, sha256 in `internal/install/install.sh`, caveat C41) into `/usr/local/lib/zero/openshell-0.1.10`, links the CLI to `/usr/local/bin/openshell`, and SPIRE 1.12.4 into `/usr/local/lib/zero/spire-1.12.4` (0068; the path is also hardcoded in `internal/zero/identity.go`). zero thereby carries other projects' checksums, upgrade path and the trust problem of C41.

The user decided on 2026-12-14: zero installs no OpenShell, SPIRE or other tools. They are external dependencies, recommended through uniget (`uniget install openshell`). People bring their own builds, their own SPIRE server, their own binary locations, and all of it is declarative configuration.

Facts (checked 2026-12-14):

- uniget's `openshell` package has only the CLI, no `openshell-gateway` (C67, uniget-org/backlog#189). uniget has no SPIRE package.
- The `openshell` CLI already reads `OPENSHELL_GATEWAY` to pick a gateway; zero passes `--gateway` on every call to stay independent of it (`internal/sandbox/openshell/openshell.go`).
- Gateway names are fixed and recorded in sandbox state: `openshell` (podman, 17670), `openshell-docker` (docker-rootless, 17672), `openshell-docker-root` (docker, 17673); `openshell-vm` (17671) is set up by `sudo zero install --vm`, see ADR 0081 (supersedes the former `scripts/gateway-vm.sh`). SPIRE's server port is 17680.
- `/var/lib/zero/{runtimes,user,identity/on}` are today the authority for the chosen runtimes, the system user and the identity part.
- `sudo` resets the environment and `$HOME`-based paths resolve to root's home under sudo.

zero's own job at install stays: system user, subuids and linger, gateway units and their config TOML, the mTLS certificates, the podman image policy, the zero-cp unit, and for the identity part the agent units and (default) local CAs and server unit.

## Decision

1. **zero installs no third-party binaries.** install contains no download, checksum or `/usr/local/lib/zero/<tool>` path. Upgrades are the user's package manager.

2. **Host setup is a root-owned declarative file: `/etc/zero/setup.yaml`.** What root and the service user run must be decided only by root (Z-INV-1), so host setup does not live in the user's `~/.config/zero/config.yaml` (that file keeps the user's workspaces and parts, 0049). install reads exactly this path, never one derived from `$HOME`. It refuses to run if the file is not owned by root or is writable by group or others. It holds paths and names, never secret contents. zero writes it with comments when it creates it (0074 rule 2). Absent file = all defaults.

   ```yaml
   # /etc/zero/setup.yaml — host setup. sudo zero install makes the host match it.
   system_user: zero           # set at first install; must match /var/lib/zero/user
   runtimes: [podman]          # empty/absent: keep the recorded set, else detect
   identity:
     enabled: false            # absent: keep what was recorded
   openshell:
     cli: /usr/local/bin/openshell              # absent: PATH
     gateway: /usr/local/bin/openshell-gateway  # for managed gateways; absent: PATH
     driver_dir: /usr/local/libexec/openshell   # absent: found next to the gateway (rule 11)
     gateways: {}              # usually empty: runtimes derive the managed gateways
   ```

3. **`runtimes:` is the intent; `gateways:` the override.** Each runtime derives one managed gateway with its fixed name and port (facts above). `gateways:` is a map keyed by gateway name. An entry either overrides a derived gateway (key = its name, e.g. `openshell`) or adds one. zero creates no gateway that is neither derived nor declared. `openshell-vm` stays outside this file until its own issue.

   | key | managed: true | managed: false |
   |---|---|---|
   | `managed` | default for derived | required |
   | `runtime` | the runtime kind (derived: fixed) | the runtime kind it serves |
   | `port` | loopback port; default per runtime | — |
   | `binary` | per-gateway override of `openshell.gateway` | — |
   | `url` | `https://127.0.0.1:<port>` (implied) | required |
   | `ca`, `cert`, `key` | — (zero mints them) | required: paths to client mTLS files |

   Ports must be unique across gateways and must not be 17680; a collision is refused.

4. **`managed` is the one lifecycle switch.** Every gateway is an HTTPS endpoint the CLI reaches over mTLS (install already registers the local ones as `https://127.0.0.1:<port>`).
   - `managed: true`: zero owns it: writes the systemd user unit with the resolved binary, runs `config preflight` and `generate-certs`, starts and stops it, hands the login user the client cert.
   - `managed: false`: someone else runs it (container, quadlet, another host, later a Kubernetes pod, #160). zero writes no unit and no certs and never starts or stops it. install copies the given `ca`/`cert`/`key` into the login user's `~/.config/openshell/gateways/<name>/mtls/` with mode 0600 and registers the gateway with `openshell gateway add`. zero trusts the given endpoint as is.
   - The identity part is refused for a `managed: false` gateway: the local SPIRE agent cannot attest sandboxes it cannot see.
   - Overriding a derived (runtime) gateway to `managed: false` is allowed but install warns: a containerized podman/docker gateway needs the runtime socket mounted in, which is about as powerful as running it rootful.

5. **A workspace may name a gateway** (amends 0061). `runtime:` keeps naming the runtime kind; a new optional `gateway:` names a gateway of that file. Without `gateway:` the derived gateway of the runtime is used, as today.

6. **Binary resolution: explicit override, then file, then PATH; and every result is checked.** For each binary: `ZERO_OPENSHELL_BIN` → `openshell.cli` → `openshell`; `ZERO_OPENSHELL_GATEWAY_BIN` → `gateways.<name>.binary` → `openshell.gateway` → `openshell-gateway`; `ZERO_SPIRE_SERVER_BIN` / `ZERO_SPIRE_AGENT_BIN` → `identity.spire_server` / `identity.spire_agent` → PATH. The overrides use zero's own names (`OPENSHELL_GATEWAY` belongs to the CLI) and apply only when passed explicitly (`sudo ZERO_…=… zero install`; sudo drops them otherwise). install refuses a resolved binary that is not owned by root or that it, or any parent directory, is writable by group or others. install records the resolved paths in `/var/lib/zero/paths`; the non-root zero CLI and zero-cp read only that record, so they run what install checked.

7. **External SPIRE server is first-class.** Under `identity.external` (`address`, `trust_domain`, `bundle`, and `agent_cert`/`agent_key` for x509pop node attestation, signed by a CA the server trusts) zero runs no local server unit and creates no local CAs; agents join the given server. Other node attestors are out of scope. The trust domain (default `openshell.local`) is recorded in `/var/lib/zero/paths` and used by install and by the runtime alike, not hardcoded.

8. **Fail fast, say the fix, show the setup.** A missing or rejected binary stops install before it changes anything, with exactly one line naming the fix (e.g. `openshell-gateway not found; install it: uniget install openshell`, or the key in `/etc/zero/setup.yaml`). The first-run screen checks this before it asks anything. `zero doctor` prints the effective setup — defaults merged with the file — and where each value came from (default, file, override, PATH), plus each gateway and the recorded binary versions.

9. **C41 is retired.** C67 tracks the missing uniget gateway package.

10. **Daily use touches none of this.** With no `/etc/zero/setup.yaml` and the tools on PATH, `sudo zero install` behaves as today and every daily command is unchanged. The file exists for the people who need it, not as a step everyone must take.

## Migration (existing installs)

- Authority: `system_user` must equal `/var/lib/zero/user` if that exists (0064; no rename). `runtimes` and `identity.enabled`, when set, replace the records; when absent, the records are kept as today.
- The next `sudo zero install` rewrites the units to the resolved binaries; gateway names, ports, state and certs stay, so sandboxes survive (one restart, C62 applies).
- `/usr/local/bin/openshell` is removed only if it is zero's old link into `/usr/local/lib/zero/`; a file installed by uniget or others is left alone. `/usr/local/lib/zero/openshell-*` and `spire-*` are left in place; install prints how to remove them.
- With no external binary installed, install stops (rule 8) and running gateways keep their old units until it succeeds.

## Consequences

- Two files with two owners: `/etc/zero/setup.yaml` (root, host) and `~/.config/zero/config.yaml` (user, workspaces). Both declarative.
- Trust moves to the user's package source; zero gains the ownership check and the path record to test.
- `internal/zero/identity.go` loses its hardcoded SPIRE path and trust domain; install.go's version check uses the recorded binaries.
- A team or Kubernetes gateway later is a `managed: false` entry; building that path waits for #160.
- ADR 0063's image allowlist stays; only its pin and download go.
- Docs that say zero downloads OpenShell change with the code (#224).

## Amended 2026-12-14 (PoC 47, #222)

PoC 47 ran an external OpenShell 0.1.12 (release tarballs, uniget CLI) with zero's settings: 15 PASS, and three facts the rules above did not cover.

11. **An external OpenShell is CLI + gateway + one driver per runtime.** Since 0.1.11 the podman, Docker and VM drivers are separate binaries (`openshell-driver-<name>`) the gateway launches. zero names the driver directory explicitly instead of relying on the gateway's search: `openshell.driver_dir` in `/etc/zero/setup.yaml`, default the first existing of `<gateway dir>/../libexec/openshell`, `<gateway dir>`, `/usr/libexec/openshell`, `/usr/local/libexec/openshell`. install writes it as `driver_dir` into each gateway's TOML, checks each needed driver with the same root-ownership rule (rule 6) and records it in `/var/lib/zero/paths`. A missing driver is one line naming it and the directory; preflight's own message is misleading (C68).
12. **zero declares the OpenShell versions it supports.** zero names a minimum (0.1.12: driver layout and certificate order as above) and the version it was last tested with. install refuses a CLI or gateway below the minimum and refuses a CLI and gateway of different versions, each with one line naming the fix; above the tested version it warns and goes on. `zero doctor` shows both. Raising either is a code change with a PoC run.
13. **Certificates before `gateway add`.** The 0.1.12 CLI's `gateway add --local` needs the client certificates in place; install writes them first, then registers.

- Official `.deb`/`.rpm` packages exist since 0.1.12 (`/usr/bin`, `/usr/libexec/openshell`) and pass rule 6. Since 2026-12-15 `uniget install openshell` installs the CLI, gateway and drivers together in `/usr/local/bin` (uniget-org/backlog#189 fixed, C67 resolved); zero finds the drivers next to the gateway, so a uniget host needs no setup file. The packages' user unit `openshell-gateway.service` has the same name as zero's podman gateway unit; zero's unit lives in the service user's `~/.config/systemd/user` and takes precedence, and zero never enables the packaged one.
- Existing installs run 0.1.8 or 0.1.10 gateways; moving them to 0.1.12 migrates gateway state (as in 0063) and restarts sandboxes once (C62). Part of #222's migration check.

## Build order

1. #221 — upstream uniget gateway package (filed, C67).
2. #222 — core: no downloads, `/etc/zero/setup.yaml` loader, binary resolution and ownership check, path record, migration, doctor setup view, one-line fixes.
3. #227 — gateways you run yourself (`managed: false`) and the workspace `gateway:` key.
4. #223 — SPIRE external and external server.
5. #224 — setup guide and `scripts/setup.sh`.
6. #225 — package zero for uniget.
7. #226 — workspace files and comment-keeping writes (0074).
