---
title: Install
weight: 20
description: "Install zero, one sandbox provider, and sign in to GitLab and a model."
---

Install zero and one sandbox provider. Other providers are on [Sandbox providers](../sandbox-providers/).

## You need

| Tool | Why |
|---|---|
| Linux on x86_64 with systemd | runs the sandboxes |
| `go` 1.27 and `make` | builds zero |
| `podman` | runs the sandbox containers |
| OpenShell 0.1.12 or newer | runs the sandboxes |
| `glab`, signed in to GitLab | creates the agent's GitLab access |
| `opencode`, signed in to GitHub Copilot | the agent's model |

Install OpenShell with uniget:

```sh
sudo uniget update
sudo uniget install openshell
openshell --version && openshell-gateway --version
```

Both must print the same version.

## Sign in

```sh
glab auth login --hostname HOST --use-keyring
opencode auth login
```

Replace `HOST` with your GitLab host. `--use-keyring` keeps the token out of plain text.

## Build and install

Run as your normal user, not with `sudo`:

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
make install
```

`make install` asks for your password for the setup step. It sets up the sandbox service for the container tool it finds.

> **Do not use `--docker` unless podman and rootless Docker do not work.** The system Docker daemon runs as root. Whoever can reach its socket controls the computer, so a flaw in the sandbox becomes a path to root.

## Check

```sh
zero doctor
```

`ok` means the check passed. `FAIL` names the fix. Run `zero doctor` again after each fix.

## Next

[Start here](../start-here/): run your first sandbox.
