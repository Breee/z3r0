---
title: Install
weight: 20
description: Install the zero CLI, one sandbox provider, and sign in to GitLab and a model.
---

This page gets zero onto your computer with one sandbox provider. Each step says what it changes and how to check it. Other providers and their setup are on [Sandbox providers](../sandbox-providers/).

## What you need

| Tool | Why |
|---|---|
| Linux on x86_64 with systemd | the sandboxes run as systemd services |
| `go` 1.27 and `make` | to build zero |
| `podman` and its rootless helpers (`newuidmap`, `newgidmap`, `passt`, `netavark`, `slirp4netns`) | runs the sandbox containers |
| OpenShell **0.1.12 or newer** | runs the sandboxes. zero refuses older versions and warns about newer ones it was not tested with. Install it with [uniget](#openshell) |
| `glab`, signed in to your GitLab | zero creates the agent's GitLab access with it |
| `opencode`, signed in to GitHub Copilot | the agent's model, by default |

## OpenShell

zero needs OpenShell **0.1.12 or newer**; 0.1.12 is the oldest version it runs with, and the newest it was tested with. The uniget catalog serves this version:

```sh
sudo uniget update
sudo uniget install openshell
openshell --version && openshell-gateway --version
```

Both commands must print the same version, and it must be 0.1.12 or newer. If they differ, zero refuses to continue. A newer version than 0.1.12 works, but zero prints a warning.

## Sign in to GitLab

```sh
glab auth login --hostname HOST --use-keyring
```

Replace `HOST` with your GitLab host, for example `gitlab.example.org`. Use `--use-keyring`: without it, `zero doctor` warns that the token is stored in plain text.

## Sign in to a model

Pick one:

- **GitHub Copilot through opencode** (default): run `opencode auth login`. zero copies this sign-in into the sandbox.
- **[AI model service](../providers/)**: set `parts.models: litellm` and your provider keys in zero's config. No Copilot sign-in needed.

## Build and install zero

Run this as your normal user, not with `sudo`:

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
make install
```

`make install` builds `bin/zero` and `bin/zero-cp`, then runs `sudo bin/zero install`. Setup runs these steps:

1. **Checking this computer**: finds OpenShell and the container tools. It stops with one line if something is missing.
2. **Creating a service user for zero**: the sandboxes run as the user `zero`, not as your login.
3. **Updating what was set up before**: stops services that are no longer chosen.
4. **Setting up each sandbox service**: one per container tool, for example podman.
5. **Giving your login access to the sandbox services**.
6. **Starting zero's helper** (`zero-cp`), which checks pushes from the agent and renews its GitLab access.

Which tools a first install sets up: every safe container tool it finds on this computer. On a terminal, setup asks first, with the found tools preselected. Without a terminal it sets them all up. It never sets up the system Docker daemon or MicroVMs unless you ask.

Setup shows each step on a terminal and waits for `Press enter to go on`. Add `--plain` to print plain lines instead.

## Check the install

```sh
zero doctor
```

Each check prints one line:

- `ok`: the check passed.
- `na`: the feature is off by choice (for example the identity part).
- `skip`: the check needs `sudo`. Run `sudo zero doctor` to see it.
- `FAIL`: something is missing. The line names the fix. Run `zero doctor` again after each fix.

`zero doctor` exits with an error when any check fails. Until opencode is installed and signed in, `model sign-in` fails. That is expected at this step.

## Next

[Your first workspace](../getting-started/): start a sandbox with opencode in it.
