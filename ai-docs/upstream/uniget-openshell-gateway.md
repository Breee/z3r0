# uniget: package openshell-gateway (the sandbox daemon)

- Project: uniget-org/tools (package `openshell`); issues tracked in uniget-org/backlog
- Reported: 2026-12-14 — https://gitlab.com/uniget-org/backlog/-/issues/189 (uniget-org/backlog#189); updated 2026-12-14: drivers needed too (OpenShell 0.1.11+, PoC 47); fixed upstream 2026-12-15 (tools@b80ca26e, issue closed)
- zero caveat: C67
- Seen with: uniget v0.30.1, openshell package 0.1.12 (CLI-only)

## Summary

uniget's `openshell` package installs only the `openshell` CLI (the musl
tarball `openshell-<arch>-unknown-linux-musl.tar.gz`). It does not install
`openshell-gateway`, the daemon that actually runs the sandboxes. zero (and
any other consumer that drives sandboxes) needs the gateway as a host
dependency; today it must fetch the separate gateway tarball itself.

## Reproduction

```
uniget install openshell
command -v openshell          # /usr/local/bin/openshell  -> OK
openshell --version           # openshell 0.1.12          -> OK
command -v openshell-gateway  # (nothing)                 -> MISSING
```

## Expected

`uniget install openshell` (or a companion package `openshell-gateway`) also
provides `openshell-gateway` on PATH, so consumers can run the daemon without
downloading release tarballs themselves.

## Actual

Only the CLI is installed:

`tools/openshell/Dockerfile.template` downloads solely

```
url="https://github.com/NVIDIA/OpenShell/releases/download/v${version}/openshell-${arch}-unknown-linux-musl.tar.gz"
```

and extracts `openshell`. The gateway ships in a separate artifact
(`openshell-gateway-<arch>-unknown-linux-gnu.tar.gz`, glibc-linked) that the
package never references.

## Notes for the fix

- Add a `tools/openshell-gateway/` package (or extend `tools/openshell/`) that
  downloads `openshell-gateway-${arch}-unknown-linux-gnu.tar.gz` from the same
  release and installs `openshell-gateway` to `${prefix}/bin/`.
- The gateway is glibc-linked (not musl); the `check-github-release-asset`
  guard and a `--version`/`-h` smoke check apply the same way.
- zero's install then reduces to resolving `openshell-gateway` from
  PATH (optionally overridden by config) instead of pinning and downloading a
  tarball itself.

## Update 2026-12-14 (PoC 47): drivers

Since OpenShell 0.1.11 the compute drivers are separate binaries (`openshell-driver-{podman,docker,vm}`) the gateway launches; it finds them next to itself, in `/usr/local/libexec{,/openshell}`, `/usr/libexec/openshell`, `~/.local/libexec/openshell` or `driver_dir`. A uniget package should install them to `${prefix}/libexec/openshell/` (as the official `.deb` does under `/usr`). Posted as a comment on uniget-org/backlog#189.

## Fixed 2026-12-15

uniget-org/backlog#189 closed by the maintainer, fix in tools@b80ca26e. `uniget install openshell` (0.1.12) installs into `/usr/local/bin`, owned by root: `openshell`, `openshell-gateway`, `openshell-driver-docker`, `openshell-driver-podman`, `openshell-driver-vm`, `openshell-sandbox`, `openshell-supervisor`, `openshell-prover`. The drivers sit next to the gateway, which the gateway searches (and zero's resolver too). Verified 2026-12-16: `GATEWAY=/usr/local/bin/openshell-gateway pocs/47-external-openshell/run.sh`, 12 PASS.
