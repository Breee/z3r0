---
title: Install
weight: 20
description: "Install zero, a sandbox provider and the sign-ins, then check with zero doctor."
---

This page installs everything zero needs, in order, on Linux x86_64 with systemd. Run `zero doctor` at the end; it names the fix for anything still missing.

## 1. Tools

| Tool | Why |
|---|---|
| `go` 1.27 and `make` | build zero. Install Go from [go.dev/dl](https://go.dev/dl/); the distro package is older |
| OpenShell 0.1.12 or newer | runs the sandboxes |
| `podman` with `uidmap` and `passt` | runs the sandbox containers (or rootless Docker, or the system Docker daemon with `--docker`) |
| `glab`, signed in to GitLab | mints the agent's short-lived GitLab access |
| `opencode`, signed in to GitHub Copilot | the agent's model, unless you use LiteLLM ([Providers](../providers/)) |

On a fresh Ubuntu 24.04 VM, install them with [uniget](https://github.com/uniget-org/cli):

```sh
sudo apt-get update && sudo apt-get install -y make
sudo uniget update
sudo uniget install openshell
sudo uniget install podman uidmap passt
sudo uniget install glab opencode
openshell --version && openshell-gateway --version
podman --version
```

Both OpenShell commands must print the same version.

### aardvark-dns

uniget has no `aardvark-dns` yet. Without it, the first container with a network fails and `zero doctor` reports `FAIL container tool podman network`. Install version 2.1.0, the release that matches uniget's netavark, after checking its checksum:

```sh
ver=2.1.0
cd "$(mktemp -d)"
gh release download "v$ver" --repo containers/aardvark-dns -p aardvark-dns.gz -p sha256sum
sha256sum -c --ignore-missing sha256sum        # must print: aardvark-dns.gz: OK
gunzip aardvark-dns.gz && chmod 0755 aardvark-dns
./aardvark-dns --version                        # must print: aardvark-dns 2.1.0
sudo install -m 0755 aardvark-dns /usr/local/libexec/podman/aardvark-dns
```

Without `gh`, download the two files from the [v2.1.0 release](https://github.com/containers/aardvark-dns/releases/tag/v2.1.0) and run the same checks.

## 2. zero

Build as your normal user, then copy `zero` and its helper `zero-cp` to `/usr/local/bin`. `zero install` needs `zero-cp` next to `zero`.

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
make build
sudo install -m 0755 bin/zero bin/zero-cp /usr/local/bin/
```

Or run `scripts/setup.sh` from the checkout. It installs OpenShell and podman with uidmap through uniget when they are missing, builds zero and copies `zero` only. Then copy `bin/zero-cp` as above. It is safe to run again. Add `passt` yourself, as in step 1.

## 3. Set up this computer

```sh
sudo zero install --podman
```

Use `--docker-rootless` or `--docker` instead for another container tool. `zero install` asks before it changes your podman setup (`containers.conf`, `policy.json`, lingering), and it prints the commands instead when you answer no or have no terminal. It sets the setuid bit on `newuidmap` and `newgidmap`, enables lingering and starts the service user's podman socket. It fails when it cannot start `podman.socket` for your login user.

If it reports a missing `openshell`, install OpenShell and run `sudo zero install` again.

On Ubuntu 24.04, crun 1.14.1 fails building images (`unknown version specified`) while runc works. `sudo zero doctor` warns when the sandbox service user's podman uses crun below 1.15. Fix: set `runtime = "runc"` under `[engine]` in `containers.conf`, or upgrade crun to 1.15 or later.

## 4. Sign in

GitLab. zero uses this login to mint the agent's access; the agent never gets the login itself:

```sh
zero auth login --hostname HOST
```

`HOST` is your GitLab host, for example `gitlab.com`. The token goes to the OS keyring (it needs a secret service such as GNOME Keyring or KWallet). Each sandbox gets a fine-grained project token that lasts 2 days and is revoked when the sandbox is removed.

GitHub Copilot, the agent's model. Choose GitHub Copilot in the prompt:

```sh
opencode auth login
```

To use LiteLLM instead, skip this step. See [Model providers](../providers/).

## 5. Check

```sh
cd /tmp && zero doctor
```

`ok` means the check passed. A `FAIL` line names the command that fixes it. Run `zero doctor` again after each fix. Outside a repository the GitLab project checks are skipped.

## Optional

**Other paths.** zero finds OpenShell on `PATH` and next to its gateway. For other locations, create `/etc/zero/setup.yaml` (root-owned, paths only, never secrets), then run `sudo zero install` again:

```yaml
# /etc/zero/setup.yaml
openshell:
  cli: /opt/openshell/bin/openshell
  gateway: /opt/openshell/bin/openshell-gateway
  driver_dir: /opt/openshell/libexec/openshell
opencode: /opt/opencode/bin/opencode   # the agent whose Copilot sign-in zero hands to sandboxes
```

Each path must be absolute and owned by root, with no directory writable by others.

**Identity (SPIRE).** `sudo uniget install spire` puts `spire-server` and `spire-agent` in `/usr/local/bin`. Then `sudo zero install --identity` turns on the identity part, where git fetch and push go through the gate and no GitLab access is stored in OpenShell. Use `--no-identity` to turn it off. For a SPIRE server you run yourself, zero runs no server and creates no CAs. Set `identity.enabled: true` and `identity.external` (`address`, `trust_domain`, `bundle`, `agent_cert`, `agent_key`) in `/etc/zero/setup.yaml`.

**Upgrade.** After you update zero, rebuild and run `sudo zero install` again. It restarts `zero-cp` and interrupts any `up`, `down` or `rm` still running; run that again. zero refuses workspace commands until `zero-cp` runs the new build, and `zero doctor` says so.

**Uninstall.** `sudo zero uninstall` removes what install set up and deletes every sandbox after one `yes`. Your workspaces and config stay. `zero uninstall --purge` also deletes workspaces and `~/.config/zero`, `~/.local/state/zero`. Run it without sudo for your own data.

## Next

[Getting started](../getting-started/): your first workspace.
