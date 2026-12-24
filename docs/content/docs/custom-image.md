---
title: Your own dev image
weight: 27
description: "Build the dev image on your machine and use it instead of the published ghcr.io/breee/z3r0-dev."
---

New sandboxes start from a dev image. zero uses the published `ghcr.io/breee/z3r0-dev`, pinned by digest. To use an image you built yourself, build it into the gateway user's podman storage and set `Z3R0_IMAGE`.

## Where the image is defined

The build recipe is `images/dev/Containerfile`. It is a Containerfile, so `podman` and `docker` both read it. The repo's own build script uses podman under the gateway user:

```sh
scripts/build-dev-image.sh            # tags localhost/z3r0-dev:latest
scripts/build-dev-image.sh my/dev:1   # or pick the tag
```

The script runs `podman build` as the gateway user (`zero`, or your own user when that account does not exist). It needs sudo when the gateway user exists. It prints the image ID and size.

To build without the script, using the same podman as the gateway:

```sh
sudo -u zero podman build -t localhost/z3r0-dev:latest - < images/dev/Containerfile
```

Docker works the same way (`docker build -t localhost/z3r0-dev:latest - < images/dev/Containerfile`), but only if the gateway runs on Docker. The sandbox runtime decides which store must hold the image.

## Point zero at it

```sh
export Z3R0_IMAGE=localhost/z3r0-dev:latest
zero -w NAME up
```

`Z3R0_IMAGE` replaces the published image for every sandbox created in that shell. It is read when a sandbox is created, so set it before `zero up`. Sandboxes that already exist keep the image they were created with. Run `zero -w NAME down` and `zero rm NAME` first to rebuild them on the new image.

To go back to the published image, unset the variable:

```sh
unset Z3R0_IMAGE
```

## Check

```sh
podman image inspect localhost/z3r0-dev:latest --format '{{.Id}}'   # as the gateway user
zero doctor
```

The podman policy written by `zero install` accepts `containers-storage` images, so a local tag needs no signature. Images pulled from other registries are refused unless the policy lists them.

## Not verified

This page was written without a container build on the development machine (it needs sudo). The commands above are the repo's own, but the end-to-end `zero up` with a local tag has not been run.

## Next

[Setup](../setup/): installing zero and its dependencies. [Install](../install/): tools and sign-ins.
