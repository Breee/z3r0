---
title: Workspace files
weight: 40
description: Where workspaces are defined, how to edit them by hand, and what zero does when it saves them.
---

A workspace is a named set of directories, a sandbox, and a policy. zero keeps them in YAML files you can edit with any editor. You never need a command to change a workspace. The screen can change it too; both write the same files.

## Where they live

zero uses one main config file and an optional folder next to it:

```
~/.config/zero/config.yaml            main file
~/.config/zero/workspaces.d/          one file per workspace (optional)
  <name>.yaml
```

Use the main file for a few workspaces. Use `workspaces.d/` when you want one file per workspace, for example to put a single workspace under version control.

The name-to-ID mapping is separate state, written only by zero:

```
~/.local/state/zero/workspaces.yaml
```

Do not edit that mapping. A workspace's sandbox, state and other technical names use its fixed ID (`z-` plus 12 hex digits), while zero's output shows the workspace name.

## One workspace

A workspace needs at least one directory. Everything else is optional.

```yaml
# workspaces.d/app.yaml
directories:
  - ~/repos/app
sandbox_backend: podman
```

The name is the file name without `.yaml`, so this file defines the workspace `app`. A name can be any text up to 100 characters. It cannot start with `-`, and it cannot start or end with a space.

`sandbox_backend` is optional. It takes `podman`, `docker-rootless`, `docker` or `vm` (a MicroVM, ADR 0061). The old key `runtime` is an error.

## Rules for `workspaces.d/`

- Only files named `<name>.yaml` belong there. Any other file, or a subfolder, is an error.
- A name defined in `config.yaml` and again in `workspaces.d/` is an error. Keep one.
- An unknown key or a sandbox backend zero does not support is an error. zero names the file and the problem and stops. It never guesses.

Every error names the file, so you can fix it directly.

## What zero keeps when it saves

zero writes the main file itself when you change something on the screen. It keeps:

- your comments,
- the order of your keys,
- workspaces that live in `workspaces.d/` (zero does not copy them into the main file).

A workspace zero creates gets the head comment `# created by zero`. Delete it if you like.

## Changing a workspace

1. Open the file and change the value.
2. Run `zero up` to start the workspace.

The runtime is fixed by the first `zero up`. To change it, see [Getting started](../getting-started/).

To rename a workspace, use `zero -w OLD workspace rename NEW`. This also recovers a rename made by hand in the config: run the command with the old name zero still has in its mapping and the new name in the config. zero then keeps the same ID, sandbox, access and state.

## See also

- [Policy](../policy/): hosts, capabilities and tools for a workspace
- [Commands](../commands/): the `zero workspace` and `zero up` commands
