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
| `glab`, signed in to GitLab | mints the agent's short-lived GitLab token |
| `opencode`, signed in to GitHub Copilot | gives the agent its model |

Install OpenShell with uniget:

```sh
sudo uniget update
sudo uniget install openshell
openshell --version && openshell-gateway --version
```

Both must print the same version.

## Sign in

Sign in to GitLab. zero uses this login to create the agent's access. It does not give the agent this login:

```sh
glab auth login --hostname HOST --use-keyring
```

Replace `HOST` with your GitLab host. `--use-keyring` keeps the token out of plain text.

For each sandbox, zero uses this login to mint a short-lived fine-grained project token. The token expires after 2 days, and zero revokes it when the sandbox is removed. The agent only gets that token.

Sign in to GitHub Copilot. This is the model the agent uses. It runs `opencode auth login`, so choose GitHub Copilot in the prompt:

```sh
opencode auth login
```

## Build and install

Run as your normal user, not with `sudo`:

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
make install
```

`make install` asks for your password for the setup step. It sets up the sandbox service for the container tool it finds.

After that, `zero` works from any directory. The install copies the binary to `/usr/local/bin/zero`, so you do not need to stay in the checkout. Re-run `sudo bin/zero install` from the checkout after you update zero.

If `make install` stops with `openshell not found`, install OpenShell first and run it again:

```sh
uniget install openshell
```

Or follow [uniget](https://docs.uniget.dev) to install uniget itself.

## Check

```sh
zero doctor
```

`ok` means the check passed. `FAIL` names the fix. Run `zero doctor` again after each fix.

## Identity (SPIRE) from setup config

zero installs no SPIRE. For the identity part (`sudo zero install --identity`) it reads the SPIRE binaries and trust domain from the root-owned `/etc/zero/setup.yaml`:

```yaml
identity:
  spire_server: /usr/local/bin/spire-server   # default: spire-server from PATH
  spire_agent:  /usr/local/bin/spire-agent    # default: spire-agent from PATH
  trust_domain: openshell.local               # default: openshell.local
```

Each key is optional. Absent keys take the default shown; an absent file is the same as all defaults. The overrides `ZERO_SPIRE_SERVER_BIN` and `ZERO_SPIRE_AGENT_BIN` win over the file. The resolved values are recorded in `/var/lib/zero/paths`. Paths must be absolute and owned by root.

## Next

[Start here](../start-here/): run your first sandbox.
