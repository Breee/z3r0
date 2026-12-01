---
title: Getting started
weight: 1
description: Install zero and start the first workspace.
---

## What you need

| Tool | Why |
|---|---|
| Linux on x86_64 with systemd | the installer pins OpenShell binaries for this platform |
| `podman`, `newuidmap`, `newgidmap`, `curl` | Debian/Ubuntu: `apt install podman uidmap passt curl` |
| Docker instead of podman (optional) | see [Container tools](#container-tools) |
| `go` 1.26, `make` | to build zero |
| `glab`, signed in to your GitLab host | zero creates the agent's GitLab access with it |
| `opencode`, connected to GitHub Copilot | one model path: zero copies that sign-in into the sandbox |

**Sign in to GitLab before the first start.** Use the keyring; otherwise `zero doctor` warns that the sign-in is stored in plain text:

```sh
glab auth login --hostname HOST --use-keyring
```

Replace `HOST` with your GitLab host, for example `gitlab.example.org`.

**Sign in for models.** zero has two paths: the Copilot sign-in of `opencode` on this computer (the default), or the [AI model service](../providers/). For the default path:

```sh
opencode auth login
```

For the AI model service, set `parts.models: litellm` and the model keys in zero's config instead; then no Copilot sign-in is needed.

## Install

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
make install   # as your user, not with sudo: builds bin/zero and bin/zero-cp, then runs sudo bin/zero install
```

`sudo zero install` can be run again at any time. On a first install on a terminal it asks which container tools to set up. A container tool flag or `--plain` asks nothing; the flags replace the recorded set, later runs without a flag keep it. With no terminal and no recorded set it takes every safe tool it finds, never the system Docker daemon. It does this:

1. downloads the pinned OpenShell release (the program that runs the sandboxes) and checks its checksum
2. creates the service user `zero`; the sandbox services and container tools run under it, not under your login. If that name is taken, `sudo zero install --user NAME` sets up another one
3. sets up each chosen container tool (podman: a list of allowed base systems and its podman socket), one sandbox service per tool
4. starts the sandbox services and creates `/var/lib/zero/input`, where input directories are handed over
5. gives your login access to every sandbox service
6. copies `zero` and `zero-cp` to `/usr/local/bin` and starts `zero-cp` as a user service

`zero-cp` checks every push of the agent and renews its GitLab access. With the screen, setup shows each step and ends with what was set up and `Press enter to go on`. A container tool flag or `--plain` prints plain lines instead.

When setup used the screen it then offers `Do you want a short guided start?` as your login: yes, no (never ask again), or not now. The guide shows the state of zero's parts, helps you pick a first workspace, and hands over to the normal `zero up` when you start. `no` is remembered in `~/.local/state/zero/tutorial`; the first bare `zero` also offers the guide until you answer. `zero tutorial` runs it again at any time. Without a terminal, or with `zero tutorial --plain`, it prints the six steps as plain lines and asks nothing.

## Container tools

The sandboxes run in containers. On a terminal with no flag, the first `sudo zero install` shows the tools found; space ticks, enter sets them up, esc cancels. The screen then shows each step and the next command. A container tool flag or `--plain` skips the screen; flags replace the set, later runs without a flag keep it. Without a terminal or a recorded set it takes podman and rootless Docker where found; the system Docker daemon is set up only when asked for explicitly:

| Command | Container tool | Note |
|---|---|---|
| `sudo zero install` | asks on a terminal the first time; keeps the recorded set after that; otherwise sets up podman and rootless Docker where found | podman runs rootless under the service user `zero` |
| `sudo zero install --podman --docker-rootless` | podman and a rootless Docker daemon of the service user `zero` | rootless Docker needs `dockerd-rootless.sh` and `rootlesskit` |
| `sudo zero install --docker` | sets up only the system's Docker daemon | **dangerous**, see below; for it next to podman: `sudo zero install --podman --docker` |
| `sudo zero install --user NAME` | the same, under the service user `NAME` instead of `zero` | for a host where `zero` is already a login user |

Every installed tool gets its own sandbox service (`openshell`, `openshell-docker`, `openshell-docker-root`) on its own port. `zero doctor` shows one line per tool.

Each workspace picks its container tool at the first `zero up`: a flag (`--podman`, `--docker-rootless` or `--docker`) wins, then `runtime:` in the workspace's config, then podman when it is installed, else the first installed tool. The workspace keeps that tool until `zero rm`; a flag or config value that names another one fails while the sandbox exists. To change it, run `zero rm` in that workspace, then `zero up --OTHER`. `zero ls` shows the tool in its `TOOL` column. The same applies after a change of GitLab sign-in or model sign-in: `zero rm`, then `zero up`.

**`--docker` is dangerous.** The system's Docker daemon runs as root, and whoever may use its socket controls this computer. With `--docker` the service user `zero` gets that socket. The sandbox itself is as closed as under the other tools, but a flaw in the sandbox service is then a way to root. Use it only where podman and rootless Docker are no option. `zero install` prints this warning and `zero doctor` repeats it.

Sandboxes of another tool are not moved. Differences under Docker: there is no list of allowed base systems (podman's `policy.json` has no Docker counterpart). With rootless Docker older than 29.10 an input directory on a `nosuid` filesystem cannot be mounted.

## Check the setup

```sh
zero doctor
sudo zero doctor   # checks the sandbox services' credential store only
```

`zero doctor` starts with the version of the build. It prints one line per installed container tool with the tool's name and sandbox service, and fails there if that service does not answer or runs another engine (the podman service needs the podman driver, the two Docker services the docker driver). Then it checks the service user, your access key, `zero-cp`, the identity part (`ok    identity part` when it is on and its service answers, `na    identity part: off; to turn it on: sudo zero install --identity` when it is off), the model sign-in and the AI model service. In a repository it also checks the GitLab sign-in and the GitLab project settings: a default branch that allows direct or force push, merging without a green pipeline, and CI variables that are not protected. These settings keep a pushed branch from doing damage, so fix them before the agent works on the project.

`model sign-in` fails when `opencode` on this computer has no GitHub Copilot sign-in; the line names the fix (`opencode auth login`). When every workspace uses the [AI model service](../providers/), the line is `na` instead. In a repository that is not on GitLab, `zero doctor` says that GitLab cannot be checked: the setup is fine, but the agent cannot push that repository. `zero doctor` ends with exit code 1 when a line says `FAIL`.

## The first workspace

Start in a Git repository with a GitLab origin, then start the sandbox:

```sh
cd ~/repos/app
zero up
```

zero creates a workspace named after the directory, a sandbox `zero-app`, clones the repository into it and creates the GitLab access.

**No GitLab remote?** `zero doctor` says the repository has no origin and the agent cannot push. Add one before the first start:

```sh
git remote add origin URL
zero rm          # only if a sandbox was already created here
zero up
```

Without a GitLab origin the agent can still work inside the locked sandbox, but its commits stay there: you fetch, review and merge nothing until you add the remote and recreate the sandbox.

The first time, when the repository has no `.zero/policy.yaml`, zero asks what the agent may read and do: which package hosts it may reach (found from files like `go.mod` or `package.json`) and what it may do (read, commit and push are on; `ci.run` and `gitlab.mr.create` are off). It shows the file, writes it when you say yes and starts. Every option says in one line what it allows. Enter on every step keeps the safe default. Started from the workspace screen, the same questions show inside the screen. Without a terminal, or with `--approve`, it asks nothing and uses the default rules.

Then open the agent:

```sh
zero opencode   # opencode in this terminal (runs inside the sandbox)
zero web        # opencode in the browser
zero vscode     # VS Code on the sandbox
```

The agent commits in the sandbox and pushes to the branch `zero/app`. Fetch that branch on the host, review it and open the merge request yourself.

`zero` without a command opens the workspace screen. Its top block shows the current workspace, zero's version and the state of zero's parts: the sandbox service per container tool, zero's helper, the AI model service, GitLab sign-in and model sign-in. Move with the arrow keys or `j`/`k` (`g` first, `G` last). `enter` or `o` opens the agent, `v` VS Code, `u` starts, `s` stops, `r` removes, `w` switches, `n` makes a new workspace, `d` describes, `/` filters, `:` runs a command, `?` lists every key, `ctrl-r` reloads, `q` quits, `esc` clears the filter. `u` shows the start steps inside the screen, with a tick and a time for each step; `ctrl+c` stops a running start, and `a` answers in the terminal if the rules widened. On an empty list, `n` is the way to add the first workspace; you can also run `zero up` in a Git repository.

## More than one directory

A workspace can hold several repositories and directories that are not repositories:

```sh
zero ctx new team ~/repos/app ~/repos/web ~/notes/specs
zero -c team up
```

Repositories are cloned into the sandbox. Other directories are copied in read-only as input (limit 100 MiB, change it with `zero up --max-input MiB`). One GitLab access covers all projects of the workspace.

## Stop and remove

```sh
zero pause      # stops the sandbox and revokes its access; zero up continues (not for --vm)
zero rm         # deletes the sandbox; lists work that is not pushed and asks for the name
```

`zero rm` keeps the workspace, so `zero up` makes a new sandbox for it. `zero ctx rm NAME` deletes the workspace too.

## Shell completion

```sh
echo 'source <(zero completion bash)' >> ~/.bashrc
```
