# PoC 47 — OpenShell as an external dependency (#222)

Question: does a sandbox run when OpenShell comes from outside zero (a gateway and driver zero did not install, the CLI from uniget) with zero's own gateway settings and image policy?

Answer: **yes, 15 PASS** (2026-12-14, OpenShell 0.1.12, CLI from uniget at `/usr/local/bin/openshell`, podman 6.2.0 from uniget, Ubuntu 26.04).

Run: `pocs/47-external-openshell/run.sh` (as the login user, no sudo; throwaway podman service, gateway on port 17695; removes everything). `VER=` and `PORT=` override.

## What it shows

- The gateway and the podman driver come from the release tarballs, checked against the release's own checksum files (`openshell-gateway-checksums-sha256.txt`, `openshell-checksums-sha256.txt`), laid out like a `/usr/local` install: `PREFIX/bin/openshell-gateway`, `PREFIX/libexec/openshell/openshell-driver-podman`.
- CLI on PATH (uniget) and gateway have the same version.
- zero's gateway settings from `install.sh` (`fail_closed`, `allow_driver_config`, `enable_bind_mounts`, `resource_admission` off) pass `config preflight` on 0.1.12 once the driver is installed.
- zero's podman image policy (default reject plus zero's allowlist) is enough for OpenShell 0.1.12's images.
- A sandbox with zero's policy becomes Ready, runs in podman, the agent is not root, a host outside the policy is refused.

Also with uniget's own install: `GATEWAY=/usr/local/bin/openshell-gateway pocs/47-external-openshell/run.sh`, **12 PASS** (2026-12-16; since uniget's fix of 2026-12-15 `uniget install openshell` brings the gateway and the drivers next to it in `/usr/local/bin`). The tarball-only checks (checksums, missing driver) are skipped in that mode.

## Findings for #222

1. **Drivers are separate binaries since 0.1.11** (release notes: "VM, Podman, and Docker sandboxes now run through separate driver binaries that the gateway launches"). The gateway finds them next to itself, in a conventional libexec path (`~/.local/libexec/openshell`, `/usr/libexec/openshell`, `/usr/local/libexec{,/openshell}`), or via `driver_dir` in `[openshell.gateway]`. An external OpenShell is CLI + gateway + one driver per runtime.
2. **Without the driver, `config preflight` reports `category=malformed detected_version=2 … migrate it`**, which names neither the driver nor the path (caveat C68; upstream ai-openshell/openshell#3959, related PR #6120).
3. **CLI 0.1.12 `gateway add --local` needs the client certificates in place first** ("mTLS certificates for gateway … were not found"); 0.1.10 wrote its own and `install.sh` overwrote them afterwards. install must write the certificates, then add.
4. The 0.1.12 release also ships an official `.deb`/`.rpm` (`/usr/bin/openshell`, `/usr/bin/openshell-gateway`, `/usr/libexec/openshell/openshell-driver-*`, and a user unit named `openshell-gateway.service`, the same name as zero's podman gateway unit).
5. The uniget-installed podman on this host ships no `policy.json` at all; podman then refuses every pull. zero's install writes one for its user, so zero is not affected; a caller's own podman is.

## Not shown

- As installed systemd units under the service user (that is #222's live check).
- Docker drivers (rootless and rootful), the VM driver.
- An upgrade of an existing install (0.1.8/0.1.10 state) to 0.1.12.
