# uniget: OpenShell 0.1.13 has no compute drivers

- Project: uniget-org/tools, package `openshell`
- Reported: https://gitlab.com/uniget-org/backlog/-/work_items/191 (2026-12-18)
- zero caveats: C67/C68; compatibility: #247
- Tested recipe: branch `fix-openshell-drivers`, commit `f302d61` (MR not yet submitted: the fork requires Git LFS objects)

## What

uniget's OpenShell 0.1.13 recipe downloads `openshell-gateway` and the sandbox/supervisor tarballs, but no compute driver. OpenShell 0.1.13 release notes say that Linux packages and the Docker, Podman and VM driver artifacts moved to `ai-openshell/packages` and `ai-openshell/desktop`.

The new official package contains `openshelld` instead of the legacy `openshell-gateway` plus external `openshell-driver-*` files. zero 0.1.12 support cannot use that layout yet (#247); do not add links or aliases to pretend otherwise.

## Evidence

Official `ai-openshell/packages` prerelease `v0.1.14-pre.2` (`prereleases` tag), Debian version `0.1.14~pre.2-1`:

- `/usr/bin/{openshell,openshell-migrate,openshelld}`
- `/usr/lib/openshell/{openshell-sandbox,vm-kernel}`
- `/etc/openshell/gateway.toml` and `/usr/lib/systemd/user/openshelld.service`
- matching CLI and daemon versions `0.1.14-pre.2`

The recipe downloads and verifies that `.deb`, then maps `/usr` to uniget's `/usr/local` layout. It includes the daemon, shared sandbox runtime, VM kernel, configuration, user unit and shell completions.

## Local build and installation

Build with the repository-generated Dockerfile and an isolated BuildKit builder. Install into an isolated HOME or `--prefix`; do not overwrite the host installation for a recipe test.

```sh
make tools/openshell/Dockerfile tools/openshell/manifest.json
DOCKER_CONFIG=/tmp/opencode/docker-config docker buildx build tools/openshell \
  --builder uniget-local --build-arg branch=fix-openshell-drivers \
  --build-arg ref=fix-openshell-drivers --build-arg name=openshell \
  --build-arg version=0.1.14-pre.2 --build-arg deps= \
  --build-arg tags=org/nvidia,ai,agent,category/security,lang/rust,type/cli,type/daemon,stability/prerelease \
  --platform linux/amd64 --sbom=false --provenance=false \
  --tag ghcr.io/uniget-org/tools/openshell:0.1.14-pre.2 \
  --output type=tar,dest=tools/openshell/image.tar,oci-mediatypes=true \
  --progress plain
```

The archive was installed with uniget v0.30.8 using upstream's test-only `UNIGET_IGNORE_METADATA_SIGNATURE=1` and `--path-to-tar-mappings` approach in isolated directories. This bypass was never enabled for the real configuration and is not normal signed-install verification.

Verified 2026-12-18:

- buildx archive build: PASS
- clean isolated user install, healthcheck and version: PASS
- clean isolated global-prefix install, healthcheck and version: PASS
- CLI and daemon both report `0.1.14-pre.2`: PASS
- packaged daemon loads its configuration and selects podman: PASS (three-second smoke test; no gateway registration, sandbox or credentials)
- `git diff --check`: PASS

Not shown: a stable signed-registry install, a running sandbox, or compatibility with zero. The package is a prerelease, not a stable 0.1.14 release. The `prereleases` release tag is shared by prereleases; update automation needs upstream review before merge.

## Separate user-install bug

Both clean installs and reinstalls put `etc/systemd/user/openshelld.service` under `~/.local/etc`, not `~/.config/systemd/user`. `setDefaultPathRewriteRules` prepends the empty-prefix rewrite before `SetUserConfig` tries to match `etc/systemd/user/`, so the latter cannot match. Reported as https://gitlab.com/uniget-org/backlog/-/work_items/192. No recipe workaround; zero requires a root-owned global installation.
