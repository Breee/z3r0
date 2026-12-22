---
title: Getting started
weight: 1
description: Install zero, sign in, and start the first workspace.
---

This page takes a computer from nothing to a running agent sandbox. Each step says what it changes and how to check it.

## Requirements

| Tool | Why |
|---|---|
| Linux on x86_64 with systemd | the sandbox services are systemd units; the identity part is pinned for x86_64 |
| OpenShell **0.1.12**: `openshell`, `openshell-gateway` and a driver per container tool | runs the sandboxes. These binaries must be owned by root. 0.1.13 does not publish Linux driver archives; do not use it. See [Install OpenShell](#install-openshell). |
| `podman`, `newuidmap`, `newgidmap`, `curl`, `passt`, `netavark`, `slirp4netns` | runs rootless containers. Also install your distribution's container image policy (`/etc/containers/policy.json`). On Ubuntu, the policy package is `golang-github-containers-common`. |
| Docker (optional) | see [Container tools](#container-tools) |
| KVM, `e2fsprogs` and `openshell-driver-vm` (optional) | runs MicroVMs. `/dev/kvm` and group `kvm` must exist. On Debian or Ubuntu: `apt install e2fsprogs`. |
| `go` 1.26 and `make` | to build zero |
| `glab`, signed in to your GitLab host | zero creates the agent's GitLab access with it |
| `opencode`, signed in to GitHub Copilot | the default model path: zero copies this sign-in into the sandbox |

### Install OpenShell

zero currently requires **0.1.12**. The uniget catalog serves this version:

```sh
sudo uniget update
sudo uniget install openshell
openshell --version && openshell-gateway --version
```

Both version commands must print `0.1.12`.

### Sign in to GitLab first

Use the keyring. Without it, `zero doctor` warns that the sign-in is stored in plain text.

```sh
glab auth login --hostname HOST --use-keyring
```

Replace `HOST` with your GitLab host, for example `gitlab.example.org`.

**If your account is a GitLab administrator.** zero works with it and only ever touches the tokens it made for your user. But while the instance's Admin Mode is off, your login could reach every user's tokens, so `zero up`, `zero ls` and `zero doctor` warn. GitLab's fix is Admin Mode (Admin area > Settings > General > Sign-in restrictions): then your normal login acts as a normal user, and admin rights need a fresh sign-in or a token with the `admin_mode` scope. glab's sign-in never asks for that scope.

### Sign in for models

zero has two model paths:

- **Copilot sign-in of `opencode`** (default). Run `opencode auth login`. zero copies the sign-in into the sandbox.
- **[AI model service](../providers/).** Set `parts.models: litellm` and the provider keys in zero's config. No Copilot sign-in is needed.

## Install

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
make install   # run as your user, not with sudo
```

`make install` builds `bin/zero` and `bin/zero-cp`, then runs `sudo bin/zero install`. You can run `sudo zero install` again at any time. On an old pre-release install that still has the `openshell` service user, run `sudo bin/zero install` from the new checkout, not the old `/usr/local/bin/zero`. Setup shows how to stop and remove that user; its sandboxes are not carried over (ADR 0064). An old `/usr/local/bin/openshell` link must be replaced by the host's OpenShell package first.

On a terminal, every setup asks which sandbox services to set up. Flags or the recorded set preselect the answer; enter keeps that selection. `--plain` skips the question. A flag replaces the recorded set; a later plain run without a flag keeps it. Without a terminal and without a recorded set, setup takes every safe container tool it finds. It never takes the system Docker daemon or the MicroVM service unless you ask for it.

Setup does six things:

1. checks your OpenShell before it changes anything: the CLI, the gateway and a driver per chosen sandbox service must be owned by root and at least 0.1.12. Install 0.1.12: newer releases may warn, and 0.1.13 has no Linux driver archives. It finds them on `PATH` and next to the gateway; `/etc/zero/setup.yaml` can name other places. If something is missing, setup stops with one line that says what to install. It also refuses a gateway or identity port held by another process and names its process and PID; a gateway already managed by zero is allowed.
2. creates the service user `zero`. The sandbox services and container tools run under this user, not under your login. If the name is taken, `sudo zero install --user NAME` uses another one.
3. sets up each chosen container tool. For podman this includes a list of allowed base systems and the podman socket. Each tool gets one sandbox service.
4. starts the sandbox services and creates `/var/lib/zero/input`, where input directories are handed over
5. gives your login access to every sandbox service
6. copies `zero` and `zero-cp` to `/usr/local/bin` and starts `zero-cp` as a systemd user service

`zero-cp` checks every push of the agent and renews its GitLab access.

On a terminal, setup shows each step and ends with what was set up. It then waits for `Press enter to go on`. `--plain` skips the question and prints plain lines instead.

After a setup on the screen, zero offers a short guided start: `Do you want a short guided start?` with the answers yes, no (never ask again), or not now. The guide shows the state of zero's parts, helps pick a first workspace and hands over to `zero up`. A `no` is stored in `~/.local/state/zero/tutorial`. `zero tutorial` runs the guide again. Without a terminal, or with `zero tutorial --plain`, it prints the six steps as plain lines.

## Container tools

Container sandboxes use a container tool. MicroVM sandboxes use the separate VM service. On a terminal, every `sudo zero install` lists the services it finds. Space ticks a service, enter sets up the ticked ones, esc cancels.

| Command | Result |
|---|---|
| `sudo zero install` | On a terminal: always asks, with the recorded services ticked. Otherwise: keeps the recorded set; on a first install, podman and rootless Docker where found. |
| `sudo zero install --podman --docker-rootless` | podman, and a rootless Docker daemon of the service user. Rootless Docker needs `dockerd-rootless.sh` and `rootlesskit`. |
| `sudo zero install --podman --vm` | podman and the MicroVM service. |
| `sudo zero install --docker` | the system's Docker daemon only. **Read the warning below.** For podman next to it: `sudo zero install --podman --docker`. |
| `sudo zero install --user NAME` | the same, for the service user `NAME` instead of `zero`. Use it when `zero` is already a login user. |

Each installed service gets its own port: `openshell` (podman, 17670), `openshell-vm` (MicroVM, 17671), `openshell-docker` (rootless Docker, 17672), `openshell-docker-root` (system Docker, 17673). `zero doctor` prints one line per service.

**Which tool a workspace uses.** The first `zero up` decides, in this order:

1. a flag (`--podman`, `--docker-rootless` or `--docker`)
2. `runtime:` in the workspace's config
3. podman, if installed
4. the first installed tool

The workspace keeps that tool until `zero rm`. A flag or config value that names another tool fails while the sandbox exists. To change the tool, run `zero rm` in the workspace, then `zero up` with the other flag. `zero ls` shows the tool in its `TOOL` column.

A change of GitLab sign-in or model sign-in works the same way: `zero rm`, then `zero up`.

## MicroVMs

MicroVMs are opt-in. Install the service next to podman:

```sh
sudo zero install --podman --vm
zero up --vm
```

Setup checks `/dev/kvm`, `mke2fs`, `debugfs` and the root-owned `openshell-driver-vm`. Only the service user joins group `kvm`. In a terminal, enter confirms the preselected services; without a terminal, add `--plain` to the install command. To remove the VM service, select only the other services; setup refuses if the VM service still holds sandboxes.

A MicroVM has its own Linux kernel. The VM has no NIC: the host supervisor mediates its allowed network access. Its overlay disk persists with the sandbox, but stopped MicroVMs cannot be restarted with `zero up`; remove the sandbox with `zero rm` and create it again. The identity part's Docker workload attestation does not cover MicroVMs, so they keep the stored access.

**`--docker` is dangerous.** The system Docker daemon runs as root, and whoever can use its socket controls the computer. With `--docker`, the service user `zero` gets that socket. The sandbox is as closed as under the other tools. But a flaw in the sandbox service then becomes a path to root. Use it only where podman and rootless Docker do not work. `zero install` prints this warning, and `zero doctor` repeats it.

Existing sandboxes are not moved when the set changes. Differences under Docker: there is no list of allowed base systems (podman's `policy.json` has no Docker counterpart). With rootless Docker older than 29.10, an input directory on a `nosuid` filesystem cannot be mounted.

## Check the setup

```sh
zero doctor
sudo zero doctor   # checks only the sandbox services' credential store
```

`zero doctor` reads the setup and changes nothing. It prints one line per check. Each line has a status (`ok`, `FAIL`, `na`, `warn` or `skip`). A `FAIL` line names the fix. The checks are:

- the version of the build
- one line per installed container tool. It fails if the sandbox service does not answer or runs another engine. The podman service must use the podman driver; the two Docker services must use the docker driver.
- the service user and your access key
- `zero-cp`
- the identity part. `ok    identity part` when it is on and its service answers. `na    identity part: off; to turn it on: sudo zero install --identity` when it is off.
- the model sign-in and the AI model service

Inside a repository, `zero doctor` also checks the GitLab sign-in and the project settings. Fix these before the agent works on the project:

- the default branch must not allow direct or forced pushes
- merging must require a green pipeline
- CI variables must be protected

Without these settings, a pushed branch can do damage.

`model sign-in` fails when `opencode` has no GitHub Copilot sign-in. The line names the fix (`opencode auth login`). When every workspace uses the [AI model service](../providers/), the line is `na`.

In a repository that is not on GitLab, `zero doctor` says that GitLab cannot be checked. The setup can still be fine, but the agent cannot push that repository.

`zero doctor` exits with code 1 when any line is `FAIL`.

## The first workspace

Start in a Git repository with a GitLab origin:

```sh
cd ~/repos/app
zero up
```

zero creates a workspace named after the directory, a sandbox `zero-app`, clones the repository into the sandbox and creates the GitLab access.

**No GitLab origin?** `zero doctor` reports that the repository has no origin, and the agent cannot push. Add the remote first:

```sh
git remote add origin URL
zero rm          # only if a sandbox already exists for this directory
zero up
```

Without a GitLab origin, the agent can still work in the locked sandbox. Its commits stay there, so you cannot fetch or review them until the remote exists and the sandbox is recreated.

**First-run policy.** If the repository has no `.zero/policy.yaml`, zero asks two things:

- which package hosts the agent may reach. zero finds them from files such as `go.mod` or `package.json`.
- what the agent may do. Read, commit and push are on. `ci.run` and `gitlab.mr.create` are off.

zero shows the file, writes it when you confirm, and starts. Each option says in one line what it allows. Enter on every step keeps the safe default. Started from the screen, the same questions appear inside the screen. Without a terminal, or with `--approve`, zero asks nothing and uses the default rules.

Then open the agent:

```sh
zero opencode   # opencode in this terminal, running inside the sandbox
zero web        # opencode in the browser
zero vscode     # VS Code connected to the sandbox
```

The agent commits in the sandbox and pushes to the branch `zero/app`. You fetch that branch on the host, review it and open the merge request yourself.

### The workspace screen

`zero` without a command opens the workspace screen. The top block shows:

- the current workspace and zero's version
- the state of zero's parts: the sandbox service of each container tool, zero's helper, the AI model service, the GitLab sign-in and the model sign-in

| Key | Action |
|---|---|
| `↑` `↓` or `j` `k` | move; `g` first, `G` last |
| `enter` or `d` | detail view: Overview, Activity, Agent log and Access tabs; switch with `←` `→` or `1`–`4`, `esc` back |
| `o` | open the agent or VS Code (a picker asks) |
| `u` | start the workspace; the start steps show inside the screen with a tick and a duration |
| `s` | stop (asks first) |
| `r` | remove (asks for the name) |
| `w` | switch the current workspace |
| `n` | new workspace |
| `c` | doctor: zero's checks with their fixes |
| `/` | filter; `esc` clears it |
| `:` | run a command |
| `?` | list every key |
| `ctrl+r` | reload |
| `q` | quit |

During a start, `ctrl+c` stops it. `a` answers in the terminal when the rules have widened. On an empty list, `n` adds the first workspace.

## More than one directory

A workspace can hold several repositories and directories that are not repositories:

```sh
zero ctx new team ~/repos/app ~/repos/web ~/notes/specs
zero -c team up
```

Repositories are cloned into the sandbox. Other directories are copied in read-only as input. The input limit is 100 MiB; change it with `zero up --max-input MiB`. One GitLab access covers all projects of the workspace.

## Stop and remove

```sh
zero down      # stops the sandbox and revokes its access; zero up continues (not with --vm)
zero rm         # deletes the sandbox; lists unpushed work and asks for the name
```

`zero rm` keeps the workspace, so the next `zero up` creates a new sandbox. `zero ctx rm NAME` deletes the workspace too.

## Shell completion

```sh
echo 'source <(zero completion bash)' >> ~/.bashrc
```
