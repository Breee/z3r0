---
title: Custom image
weight: 27
description: "Use your own Containerfile, or a published image, as a workspace's sandbox image."
---

New sandboxes start from zero's dev image, `ghcr.io/breee/z3r0-dev`, pinned by digest in the release. A workspace can use another image with one of two keys in `~/.config/zero/config.yaml` or its `workspaces.d/<name>.yaml`. Use one key per workspace.

## build: your own Containerfile

```yaml
workspaces:
  custom:
    directories: [/home/me/src/x]
    build: .                      # context; uses Containerfile, then Dockerfile
```

For a Dockerfile elsewhere, build args or a target stage, use the long form:

```yaml
    build: { context: ., dockerfile: docker/Dockerfile, args: { GO_VERSION: "1.24" }, target: dev }
```

- Relative paths resolve against the workspace's first directory.
- zero tags the image `localhost/zero-<workspace>`.
- Each `up` that creates a sandbox runs the build. The podman cache keeps an unchanged build fast.
- `FROM ghcr.io/breee/z3r0-dev-go:1` works as a base.

The build's `RUN` steps run on your machine, so the first build, and a build after the Containerfile changes, needs your approval:

```console
$ zero -w custom up
zero: build of /home/me/src/x/Containerfile is not approved yet (sha256 1b67a0bc93f9d392934fead55d023faadab12bd2cdb9bad23e5e04a3e49150e5); review the file, then: zero -w custom up --approve
$ zero -w custom up --approve
```

The build gets only its context directory: no zero credentials, no SSH agent and no host secrets.

## image: any image reference

```yaml
workspaces:
  api:
    directories: [/home/me/src/api]
    image: ghcr.io/breee/z3r0-dev-go:1
```

- The image is resolved to a digest at `up`, and zero prints it.
- The pull follows the podman image policy. An unlisted registry is refused.

## Errors

`image:` and `build:` together are refused when the config loads:

```console
$ zero -w api up
zero: /home/me/.config/zero/config.yaml: workspace api: image and build are exclusive; keep one
```

A Containerfile in a repository is never used unless `build:` names it. The `Z3R0_IMAGE` variable is gone: set `image:` per workspace.

## Limits

- Building inside the MicroVM sandbox is not supported. Use `image:` there.
