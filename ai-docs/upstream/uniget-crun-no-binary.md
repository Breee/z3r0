# uniget: `crun` package reports installed but ships no binary

Project: uniget (https://gitlab.com/uniget-org/cli, tools at https://gitlab.com/uniget-org/tools)
zero ref: caveat C78, issue #540. Filed: https://github.com/uniget-org/tools/issues/32003 (the GitLab tracker was not searchable from here)

## Problem

`uniget install crun` succeeds and records crun as installed, but `/usr/local/bin/crun` is not written. The image the recipe points at has no binary.

## Repro

On Ubuntu 24.04.5, uniget v0.30.9 (installed from the release tarball):

```sh
sudo uniget update
sudo uniget install crun        # INFO Installing crun 1.30.1; SUCCESS crun 1.30.1
ls -l /usr/local/bin/crun       # No such file or directory
crun --version                  # command not found
sudo cat /var/lib/uniget/manifests/crun.json   # "BinaryPresent": false, "VersionMatches": true
sudo cat /var/lib/uniget/manifests/crun.txt    # only usr/local/share/man/man1/crun.1 and krun.1
```

The image the recipe uses, `ghcr.io/uniget-org/tools/crun`, has one layer for the tag `latest` (which uniget installs as 1.30.1) and that layer is 8742 bytes: it contains `bin/` (empty), `share/man/man1/crun.1` and `krun.1`, and no `crun`. The tag `1.8.4` of the same image has a layer of 2858496 bytes that contains `bin/crun`.

## Expected

`uniget install crun` writes `/usr/local/bin/crun` and `uniget list --installed` lists it. Or it fails with a non-zero exit, when the binary is missing.

## Actual

Success is reported, `BinaryPresent` is false, no binary exists, and the tool is listed as installed.

## Versions

- uniget v0.30.9
- Ubuntu 24.04.5 LTS, amd64
- crun 1.30.1 upstream release (https://github.com/containers/crun/releases/tag/1.30.1) ships `crun-1.30.1-linux-amd64`, checksum verified; it works with podman 6.2.1 (`podman --runtime /opt/... build` of `FROM docker.io/library/alpine` + `RUN true`, exit 0).

## Impact

Users who follow a guide that says `uniget install crun` get no crun and no error. Any tool that expects `/usr/local/bin/crun` (podman's `--runtime`, Docker's runtimes) then finds nothing or falls back to the distribution's older crun (Ubuntu 24.04 ships 1.14.1, which fails `podman build` with `unknown version specified`; see zero C78).
