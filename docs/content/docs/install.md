---
title: Install
weight: 20
description: "Install zero, one sandbox provider, and sign in to GitLab and a model."
---

Install zero and one sandbox provider: podman, rootless Docker, or the system Docker daemon. `sudo zero install --podman` (or `--docker-rootless`, `--docker`) picks it.

## You need

| Tool | Why |
|---|---|
| Linux on x86_64 with systemd | runs the sandboxes |
| `go` 1.27 and `make` | builds zero. Not in a fresh Ubuntu: install Go from [go.dev/dl](https://go.dev/dl/) (the distro packages are older). The tarball is named by the full version, e.g. `go1.27.5.linux-amd64.tar.gz`; `go1.27.linux-amd64.tar.gz` does not exist |
| `podman`, with `uidmap` | runs the sandbox containers; `uidmap` provides `newuidmap` and `newgidmap` |
| `uniget` | installs OpenShell, podman and uidmap below. Not in a fresh Ubuntu: see [uniget](https://github.com/uniget-org/cli) |
| OpenShell 0.1.12 or newer | runs the sandboxes |
| `glab`, signed in to GitLab | mints the agent's short-lived GitLab token |
| `opencode`, signed in to GitHub Copilot | gives the agent its model |

On a fresh Ubuntu 24.04 VM, nothing above is installed yet. Install `uniget`
first, then the tools with it. `make` is not preinstalled either:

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

Without uniget, OpenShell comes from its release tarballs (v0.1.12, x86_64; checksums in `openshell-checksums-sha256.txt`). The CLI tarball holds only `openshell`, so the gateway and the podman driver come from their own tarballs:

```sh
v=0.1.12; base=https://github.com/NVIDIA/OpenShell/releases/download/v$v
cd "$(mktemp -d)"
for a in openshell-x86_64-unknown-linux-musl openshell-gateway-x86_64-unknown-linux-gnu openshell-driver-podman-x86_64-unknown-linux-gnu; do
  curl -sLfO "$base/$a.tar.gz"
done
curl -sLfO "$base/openshell-checksums-sha256.txt"
sha256sum -c --ignore-missing openshell-checksums-sha256.txt   # every line you downloaded must say OK
tar -xzf openshell-x86_64-unknown-linux-musl.tar.gz openshell
tar -xzf openshell-gateway-x86_64-unknown-linux-gnu.tar.gz openshell-gateway
tar -xzf openshell-driver-podman-x86_64-unknown-linux-gnu.tar.gz openshell-driver-podman
sudo install -m 0755 openshell openshell-gateway /usr/local/bin/
sudo install -d -m 0755 /usr/local/libexec/openshell
sudo install -m 0755 openshell-driver-podman /usr/local/libexec/openshell/
openshell --version && openshell-gateway --version   # must print the same version
```

zero looks for the driver in `/usr/local/libexec/openshell` next to the gateway. Podman and its helpers come from apt in this route: `sudo apt-get install -y podman uidmap passt`.

### aardvark-dns (not in uniget yet)

Podman's rootless network needs `aardvark-dns`, and uniget has no package for it yet (see [#225](https://github.com/Breee/z3r0/issues/225)). Without it the first container with a network fails at its network step, and `zero doctor` reports `FAIL container tool podman network`. Use the release that matches uniget's netavark (2.1.0). Verify the checksum before you install it:

```sh
ver=2.1.0
cd "$(mktemp -d)"
gh release download "v$ver" --repo containers/aardvark-dns -p aardvark-dns.gz -p sha256sum
sha256sum -c --ignore-missing sha256sum        # must print: aardvark-dns.gz: OK
gunzip aardvark-dns.gz && chmod 0755 aardvark-dns
./aardvark-dns --version                        # must print: aardvark-dns 2.1.0
sudo install -m 0755 aardvark-dns /usr/local/libexec/podman/aardvark-dns
```

`gh` is GitHub's CLI; without it, download the two files from the [v2.1.0 release](https://github.com/containers/aardvark-dns/releases/tag/v2.1.0) and run the same checks. `sudo zero install --podman` sets up the login user's podman too (ADR 0102). It enables `podman.socket` for you. Before it writes `~/.config/containers/containers.conf` (podman finds uniget's helpers), it asks; before it writes `~/.config/containers/policy.json` it asks, because that policy accepts every image without a signature check. Lingering (`loginctl enable-linger`, so podman keeps running after logout) is asked too. Answer no and install prints the command to run later. Without a terminal nothing is changed and the commands are printed. An existing `policy.json` is kept as it is.

`zero doctor` names each piece that is still missing and its fix:

```sh
zero doctor
```

Last, `podman run --rm docker.io/library/alpine true` must print nothing and exit 0; `zero doctor` checks the network step too. `passt` (installed above) gives rootless podman its network.

SPIRE is only needed for the identity part (see below). Install it with uniget, which puts `spire-server` and `spire-agent` in `/usr/local/bin`:

```sh
sudo uniget install spire
spire-server --version && spire-agent --version
```

zero does not install SPIRE itself. Any other absolute path works too, as long as it is owned by root (see the next section).

`zero install` sets the setuid bit on `newuidmap` and `newgidmap` itself, since
rootless podman needs it and some installers drop it (ADR 0042). It also turns
on lingering for the service user and starts its podman socket. You do not
need to do these by hand.

`sudo zero uninstall` removes the containers.conf, policy.json, linger and socket that install added for the login user, and only those.

On Ubuntu 24.04, crun 1.14.1 fails building images (`unknown version specified`) while runc works. `zero doctor` warns when podman uses crun below 1.15. Fix: set `runtime = "runc"` under `[engine]` in `containers.conf`, or upgrade crun to 1.15 or later.

Ubuntu 24.04 sets `kernel.apparmor_restrict_unprivileged_userns=1` by default. zero's rootless podman
service still works with it, as the install shows; no sysctl change is needed.

## Sign in

Sign in to GitLab. zero uses this login to create the agent's access. It does not give the agent this login:

```sh
zero auth login --hostname HOST
```

Replace `HOST` with your GitLab host. zero keeps the token in the OS keyring (`zero auth login --help`); `glab auth login --help` lists `--insecure-storage` if you want it in plain text instead. There is no `--use-keyring` flag on `zero auth login`: it fails with `unknown flag`.

For each sandbox, zero uses this login to mint a short-lived fine-grained project token. The token expires after 2 days, and zero revokes it when the sandbox is removed. The agent only gets that token.

Sign in to GitHub Copilot. This is the model the agent uses. It runs `opencode auth login`, so choose GitHub Copilot in the prompt:

```sh
opencode auth login
```

## Build and install

Build as your normal user, in the checkout:

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
make build
```

Copy both binaries (`zero` and its helper `zero-cp`) to a directory on your `PATH`, then set up the computer (asks for your password). `zero install` needs `zero-cp` next to `zero`, and it refuses to run without it:

```sh
sudo install -m 0755 bin/zero bin/zero-cp /usr/local/bin/
sudo zero install --podman
```

`zero` now works from any directory. `scripts/setup.sh` installs the missing tools and builds zero, but it copies only `zero`, not `zero-cp`. If you use it, also run `sudo install -m 0755 bin/zero-cp /usr/local/bin/zero-cp`, then `sudo zero install --podman`. See [Setup](../setup/).

After you update zero, rebuild and run `sudo zero install` again.

If `zero install` reports a missing `openshell`, install OpenShell (see the table above) and run `sudo zero install` again.

## Check

```sh
cd /tmp && zero doctor
```

`ok` means the check passed. `FAIL` names the fix. Run `zero doctor` again after each fix. Outside a repository, the GitLab project checks are skipped.

## Identity (SPIRE) from setup config

zero installs no SPIRE. Install the SPIRE server and agent with `sudo uniget install spire` (or any other root-owned install), and point zero at them below if they are not on `PATH`. For the identity part (`sudo zero install --identity`) it reads the SPIRE binaries and trust domain from the root-owned `/etc/zero/setup.yaml`:

```yaml
identity:
  spire_server: /usr/local/bin/spire-server   # default: spire-server from PATH
  spire_agent:  /usr/local/bin/spire-agent    # default: spire-agent from PATH
  trust_domain: openshell.local               # default: openshell.local
```

Each key is optional. Absent keys take the default shown; an absent file is the same as all defaults. The overrides `ZERO_SPIRE_SERVER_BIN` and `ZERO_SPIRE_AGENT_BIN` win over the file. The resolved values are recorded in `/var/lib/zero/paths`. Paths must be absolute and owned by root.

`identity.enabled: true|false` switches the identity part; absent keeps what was recorded. `zero install --identity` and `--no-identity` win over it.

### External SPIRE server

For a SPIRE server you run yourself, zero runs no server unit and creates no local CAs. The agents of the sandbox services join the given server:

```yaml
identity:
  enabled: true
  spire_agent: /usr/local/bin/spire-agent
  external:
    address: spire.corp.example:8081
    trust_domain: corp.example
    bundle:     /etc/zero/spire/bundle.crt    # root-owned
    agent_cert: /etc/zero/spire/agent.crt     # x509pop, signed by a CA the server trusts
    agent_key:  /etc/zero/spire/agent.key     # 0600
```

Install refuses a key that is not 0600 and a file outside root's ownership. Other node attestors are not supported.

## Upgrade from a team config with provider_keys

Since #428 `provider_keys` is personal: a command that zero runs on your machine lives in your own file, `local.yaml`, never in the team `config.yaml`. zero refuses a team config that still has a `provider_keys` block. Commands that load the config then fail with that refusal. zero does not move the line for you, because a command run on your machine must not come from a team file (#430, #404).

The refusal names both files. To move the block by hand:

1. Copy the `provider_keys` block from `~/.config/zero/config.yaml` into `~/.local/state/zero/local.yaml` (create it if it is missing). Keep the entries as they are, for example `openai: pass show OPENAI_API_KEY`.
2. Delete the `provider_keys` block from `~/.config/zero/config.yaml`. Do not delete the `endpoints:` list there; it stays in the team file.
3. Run `zero config list --global`. It prints `provider_keys.<name>  set` for each key, without an error.

A custom endpoint name (an entry of `endpoints:`) takes its key the same way: its command goes under `provider_keys` in `local.yaml`, under its name. `zero config set --global provider_keys.<name>` rejects an endpoint name ("unknown key"), so write the line by hand.

While the config is refused, `zero config list --global`, `zero config get --global providers` and `zero ps` still run. `zero doctor` runs; it reports the refusal's effect in its own checks. `zero config edit --personal` does not work while the team file is refused: its check loads the whole config, which refuses, so the edit is rolled back ("config not changed"). Move the block by hand first.

If you cannot move it at once, and only then:

- `zero ps` lists your workspaces, so you can see what is running.
- Once the config loads (step 3), `zero -w NAME down` and `zero -w NAME rm` work on that workspace as usual. `zero rm` takes no name.

## Uninstall

To start from scratch, remove what `sudo zero install` set up:

```sh
sudo zero uninstall
```

It lists what it will remove, including every sandbox on every gateway with its workspace, and asks for `yes`. Unpushed work in those sandboxes is lost. After `yes` it deletes the sandboxes (GitLab access is revoked, as with `zero -w NAME rm`), then prints each thing it removes. Your workspaces, team config and state stay. To delete those too:

```sh
zero uninstall --purge
```

`--purge` lists the workspaces it deletes in the plan, then deletes each workspace with its sandbox and GitLab access, then `~/.config/zero` and `~/.local/state/zero`. Run it without sudo for your own data; add sudo to also remove the host setup. Running either twice is safe.

Tools that `scripts/setup.sh` installed with uniget are removed; tools you installed another way stay.

## Next

[Start here](../start-here/): run your first sandbox.
