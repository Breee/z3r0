---
title: Install
weight: 20
description: "Install zero, one sandbox provider, and sign in to GitLab and a model."
---

Install zero and one sandbox provider: podman, rootless Docker, or the system Docker daemon. `sudo zero install --podman` (or `--docker-rootless`, `--docker`) picks it.

## Manual steps in order

On a clean Ubuntu 24.04 VM (x86_64) these are all the steps, in this order. Each is covered in its section below.

1. Install `make`, then Go 1.27.x (not 1.27.0), then uniget (see the commands below).
2. `sudo uniget update`, then `sudo uniget install openshell`, `sudo uniget install podman uidmap passt`, `sudo uniget install glab opencode`.
3. Install aardvark-dns 2.1.0 (checksum first), see [aardvark-dns](#aardvark-dns-not-in-uniget-yet).
4. Build zero (`make build`) and copy `zero` and `zero-cp` to `/usr/local/bin`.
5. `sudo zero install --podman`. Answer the questions, or run the printed commands yourself.
6. `zero auth login --hostname HOST` and `opencode auth login` (GitHub Copilot), or the LiteLLM sign-in.
7. `zero doctor` until it reports no `FAIL`.

`zero install` fails (exit 1) when it cannot start the login user's `podman.socket`. A step you answer no to (or skip without a terminal) is printed with its command and exits 0; `zero doctor` then reports it as `FAIL` until you run that command.

## You need

| Tool | Why |
|---|---|
| Linux on x86_64 with systemd | runs the sandboxes |
| `go` 1.27 and `make` | builds zero. Not in a fresh Ubuntu: install Go from [go.dev/dl](https://go.dev/dl/) (the distro packages are older). The tarball is named by the full version, e.g. `go1.27.5.linux-amd64.tar.gz`; `go1.27.linux-amd64.tar.gz` does not exist |
| `podman`, with `uidmap` | runs the sandbox containers; `uidmap` provides `newuidmap` and `newgidmap` |
| `uniget` | installs OpenShell, podman and uidmap below. Not in a fresh Ubuntu: see [uniget](https://github.com/uniget-org/cli) |
| OpenShell 0.1.12 or newer | runs the sandboxes |
| `glab`, signed in to GitLab | mints the agent's short-lived GitLab token |
| `opencode`, signed in to GitHub Copilot | gives the agent its model, unless you use an external LiteLLM (see below) |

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

Last, `podman run --rm docker.io/library/alpine true` must exit 0. The first run pulls the image and prints the pull progress; that is fine. `zero doctor` checks the network step too. `passt` (installed above) gives rootless podman its network.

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

On Ubuntu 24.04, crun 1.14.1 fails building images (`unknown version specified`) while runc works. `sudo zero doctor` warns when the sandbox service user's podman uses crun below 1.15. Fix: set `runtime = "runc"` under `[engine]` in `containers.conf`, or upgrade crun to 1.15 or later.

Ubuntu 24.04 sets `kernel.apparmor_restrict_unprivileged_userns=1` by default. zero's rootless podman
service still works with it, as the install shows; no sysctl change is needed.

## Sign in

Sign in to GitLab. zero uses this login to create the agent's access. It does not give the agent this login:

```sh
zero auth login --hostname HOST
```

Replace `HOST` with your GitLab host. zero keeps the token in the OS keyring (`zero auth login --help`); `glab auth login --help` lists `--insecure-storage` if you want it in plain text instead. There is no `--use-keyring` flag on `zero auth login`: it fails with `unknown flag`.

The keyring needs a secret service on the login session (the freedesktop Secret Service, such as GNOME Keyring or KWallet). Without one, `zero auth login litellm` cannot store its token; `--insecure-storage` keeps it in a 0600 file instead. `--insecure-storage` is a LiteLLM-only flag; the GitLab login has no such flag.

For each sandbox, zero uses this login to mint a short-lived fine-grained project token. The token expires after 2 days, and zero revokes it when the sandbox is removed. The agent only gets that token.

Sign in to GitHub Copilot. This is the model the agent uses. It runs `opencode auth login`, so choose GitHub Copilot in the prompt. You can skip this if you use an external LiteLLM (`zero config set --global litellm URL`, then `zero auth login litellm --endpoint URL`, see [Providers](../providers/)); the sandbox then has the LiteLLM models, and the Copilot models too if you signed in here.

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

After you update zero, rebuild and run `sudo zero install` again. It restarts zero-cp, the login user's helper service, when you have a user session bus. The restart interrupts any `zero up`, `down` or `rm` still running: their operation ends with an error, and the workspace state is read again after the restart, so run them again if needed. Without a user session bus, install does not restart zero-cp; it prints the command to run as your user: `systemctl --user restart zero-cp`. Until zero-cp is restarted, zero refuses every command that reads or changes a workspace and names that command; `zero doctor` reports the mismatch as a `FAIL` line. A dev build made without git information reports `unknown (built without git information)` on every build, so this check cannot tell two such builds apart.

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

[Getting started](../getting-started/): run your first sandbox.
