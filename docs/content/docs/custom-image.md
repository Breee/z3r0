---
title: Your own dev image
weight: 27
description: "Use your own Containerfile, or any published image, as a workspace's sandbox image."
---

New sandboxes start from a dev image. By default zero uses the published `ghcr.io/breee/z3r0-dev`, pinned by digest. A workspace can use another image in one of two ways, set per workspace in `~/.config/zero/config.yaml` (or in its `workspaces.d/<name>.yaml`). The two keys are exclusive.

## build: your own Containerfile

```yaml
workspaces:
  custom:
    directories: [/home/me/src/x]
    build: .                      # context; uses Containerfile, then Dockerfile
```

Long form, for a Dockerfile elsewhere, build args and a target stage:

```yaml
    build: { context: ., dockerfile: docker/Dockerfile, args: { GO_VERSION: "1.24" }, target: dev }
```

- Relative paths resolve against the workspace's first directory.
- zero tags the image `localhost/zero-<workspace>`. There is no tag key.
- Every `zero -w NAME up` that creates a sandbox runs the build. The podman layer cache keeps an unchanged build fast.
- `FROM ghcr.io/breee/z3r0-dev-go:1` works as a base.

### Approve the build

The build's `RUN` steps run on your machine, before any sandbox or policy. So the first build, and any build after the Containerfile changes, needs your approval:

```console
$ zero -w custom up
zero: build of /home/me/src/x/Containerfile is not approved yet (sha256 1b67a0bc93f9d392934fead55d023faadab12bd2cdb9bad23e5e04a3e49150e5); review the file, then: zero -w custom up --approve
$ zero -w custom up --approve
```

zero stores the approved hash as `build_approved` in the workspace's config. If the file changes, the next `up` is refused until you approve again.

The build gets only its context directory: no zero credentials, no SSH agent, no host secrets.

## image: any image reference

```yaml
workspaces:
  api:
    directories: [/home/me/src/api]
    image: ghcr.io/breee/z3r0-dev-go:1
```

- Same meaning as in Docker: `node` is `docker.io/library/node`.
- The image is resolved to a digest at `zero up`, and zero prints it: `image ghcr.io/breee/z3r0-dev-go:1 -> sha256:...`.
- The pull follows the podman policy. An unlisted registry is refused.
- Use-case images are ordinary published images, listed in the docs. There is no alias layer.

## Neither key

The workspace uses `ghcr.io/breee/z3r0-dev`, pinned by digest in the zero release.

## Errors

- `image:` and `build:` both set: refused when the config loads:

  ```console
  $ zero -w api up
  zero: /home/me/.config/zero/config.yaml: workspace api: image and build are exclusive; keep one
  ```

- A Containerfile in a repo is never used without `build:`.
- `Z3R0_IMAGE` is gone. Use `image:` per workspace.

## Not in phase 1

Building inside the sandbox VM is not supported yet. `build:` on a MicroVM workspace is refused; use `image:` there.

## Next

[Setup](../setup/): installing zero and its dependencies. [Install](../install/): tools and sign-ins.
