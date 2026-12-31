---
title: Workspace files
weight: 40
description: "Where workspaces are defined, how to edit them by hand, and how zero saves them."
---

A workspace is a name, a set of directories and a policy. zero keeps them in YAML files. Edit them with any editor, or with `zero config` ([Commands](../commands/#config)).

## Where they live

```
~/.config/zero/config.yaml        main file
~/.config/zero/workspaces.d/      optional: one file per workspace
  <name>.yaml
~/.local/state/zero/workspaces.yaml   zero's name-to-ID mapping; written by zero only
```

Put a few workspaces in the main file. Use `workspaces.d/` for one file per workspace, for example to keep one under version control. The name is the file name without `.yaml`.

## One workspace

```yaml
# workspaces.d/app.yaml
directories:
  - ~/repos/app
sandbox_backend: podman
```

- `directories` is required. Everything else is optional.
- `sandbox_backend` takes `podman`, `docker-rootless`, `docker` or `vm` (a MicroVM). It applies when the sandbox is created.
- Keys of a workspace: `directories`, `policy`, `models`, `model`, `instructions`, `skills`, `sandbox_backend`, `image`, `build`.
- A name is up to 100 characters. It cannot start with `-`, start or end with a space, or hold a control character.

## Rules for `workspaces.d/`

- Only `<name>.yaml` files belong there. Other files and subfolders are errors.
- A name in both `config.yaml` and `workspaces.d/` is an error. Keep one.
- An unknown key is an error. zero names the file and the problem and stops.

## What zero keeps when it saves

When you change a workspace on the screen or with `zero config`, zero keeps your comments and the order of your keys. It does not copy `workspaces.d/` files into the main file.

## Change a workspace

1. Edit the file, or run `zero -w NAME config set KEY VALUE`.
2. Run `zero -w NAME up`. Most changes take effect at the next `up`.

To rename a workspace, run `zero workspace rename OLD NEW`. It keeps the sandbox and access. It also works after you renamed the workspace by hand in the config: give the old name zero still knows and the new name in the config.

## See also

- [Policy](../policy/): hosts, capabilities and tools
- [Custom image](../custom-image/): a `build:` or `image:` key
