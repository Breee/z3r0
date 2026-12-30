---
title: Getting started
weight: 30
description: "Take one repository from a fresh install to an agent working on a branch."
---

**Outcome:** after this page, one repository runs in its own sandbox, an agent works on it there, and its work lands on the branch `zero/app` for you to review.

## Prerequisites

- Linux on x86_64 with systemd, and `sudo`
- `go` 1.27 and `make`
- `podman` (or Docker)
- OpenShell 0.1.12 or newer; `openshell --version` and `openshell-gateway --version` print the same version. See [Install](../install/).
- `glab`, signed in to your GitLab host: `zero auth login --hostname HOST`
- `opencode`, signed in to GitHub Copilot: `opencode auth login`
- A Git repository whose `origin` is on GitLab, with at least one commit (`zero up` refuses a repository with no commit)
- A Git user identity (`git config --global user.name` and `user.email`); the first commit fails with "Author identity unknown" without one
- For an HTTPS `origin`, git can push to your GitLab host: `git config --global credential.https://HOST.helper '!glab auth git-credential'`. `HOST` is your GitLab hostname, such as `gitlab.com`. Without it `git push` asks for a username

## Install

For the full setup (uniget, OpenShell, the container tool, optional `/etc/zero/setup.yaml`), follow [Setup](../setup/). The commands below are the short path once those are in place.

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
make build
sudo install -m 0755 bin/zero bin/zero-cp /usr/local/bin/
sudo zero install --podman
```

Use `--docker-rootless` or `--docker` instead of `--podman` if that is your container tool. Add `--vm` only if your machine has KVM and you want MicroVM sandboxes.

Check the binary:

```sh
zero version
zero help
```

## First workspace

Go to the repository, record it as a workspace, and start its sandbox:

```sh
cd ~/repos/app
zero -w app workspace create
zero -w app up
```

- `zero -w app workspace create` records this directory as workspace `app`.
- `zero -w app up` creates the sandbox and clones the repository into it. Access to the GitLab project is minted from your `glab` login, lasts up to 2 days, and zero renews it while `zero-cp` runs and the sandbox is up (`zero -w app up` renews it too).
- `-w NAME` selects the workspace. `zero workspace ls` lists them all; `zero ps` also shows status.

`zero -w app up` needs a commit in the repository. If it reports none, run `git commit --allow-empty -m init` there.

The first `up` asks a few policy questions. Enter keeps the safe default. Use `--approve` to accept the defaults without asking. Rules are in [Policy](../policy/).

To use a MicroVM for this workspace, add `--sandbox-backend vm` to its first `up`.

Start the agent:

```sh
zero -w app opencode   # in this terminal, inside the sandbox
zero -w app opencode --web   # same agent, in the browser
```

The agent commits in the sandbox and pushes to `zero/app`. Only that branch is writable from the sandbox.

## Check

```sh
zero -w app workspace inspect
zero doctor
```

`zero ps` should show the workspace as `running` with `gitlab` access and the time left. `zero -w app workspace inspect` shows the sandbox as `up`, the GitLab project the access covers, and the rules. `doctor` checks the setup and, inside the repository, its GitLab project settings.

## Review the work

On the host, fetch the branch, review it, and open the merge request yourself:

```sh
git fetch origin zero/app
git log --oneline origin/zero/app
```

## Stop and clean up

```sh
zero -w app down   # stop the sandbox and revoke its access; files stay
zero -w app up     # continue later
zero -w app rm     # delete the sandbox; lists work not pushed first
```

## Next steps

- [Commands](../commands/): every command and its flags.
- [Workspace files](../workspace-files/): several repositories in one workspace.
- [Setup](../setup/): custom OpenShell paths in `/etc/zero/setup.yaml`.
- [Policy](../policy/): what the agent may reach and do.
