---
title: Getting started
weight: 30
description: "Take one repository from a fresh install to an agent working on a branch."
---

This page takes one Git repository through the whole flow: start the sandbox, let the agent work, and review what it pushed. [Install](../install/) comes first.

```mermaid
flowchart LR
    up["zero -w NAME up"] --> agent["zero -w NAME opencode"]
    agent --> push[git push zero/NAME]
    push --> review[you fetch, review, open the MR]
```

## 0. Set up the host

Install zero's dependencies and wire the host first. [Setup](../setup/) lists the steps; the one-command path is:

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
scripts/setup.sh
```

Custom OpenShell paths go in `/etc/zero/setup.yaml`; see [Setup](../setup/#custom-paths-etczerosetupyaml). To update OpenShell on a running host, stop each running sandbox first, then:

```sh
zero -w NAME down
sudo uniget update openshell
sudo zero install
```

## 1. Start the sandbox

Go to a Git repository that has a GitLab `origin`. Create a workspace for it, then start the sandbox:

```sh
cd ~/repos/app
zero workspace new app
zero -w app up
```

`zero workspace new app` records this directory as workspace `app`. `zero -w app up` creates the sandbox and clones the repository into it. For the sandbox, zero uses your `glab` login to mint a fine-grained token for the projects of the workspace. The permissions come from the [policy](../policy/). The token expires after 2 days and is renewed while the sandbox runs. zero revokes it when the sandbox is removed.

Check it:

```sh
zero -w app status
```

Expected: the sandbox shows `running`, and the access shows `gitlab` with the time left. Run `zero ls` to list all workspaces.

## 2. Accept the first-run policy

If the workspace has no `policy:` block yet, zero asks two things:

- which package hosts the agent may reach. zero finds them from files such as `go.mod` or `package.json`.
- what the agent may do. Reading, committing and pushing are on. Running CI (`ci.run`) and creating merge requests (`gitlab.mr.create`) are off.

Enter on each question keeps the safe default. zero writes the `policy:` block into the workspace's config when you confirm. Without a terminal, or with `--approve`, zero uses the defaults and asks nothing. The rules are in [Policy](../policy/).

## 3. Open the agent

```sh
zero -w app opencode   # opencode in this terminal, running inside the sandbox
zero -w app web        # opencode in the browser
zero -w app vscode     # VS Code connected to the sandbox
```

To use a MicroVM instead of a container, add `--sandbox-backend vm` to the first `up` of a new workspace (needs KVM; see [Install](../install/)).

## 4. Review the branch

The agent commits in the sandbox and pushes to `zero/app`. On the host, fetch that branch, review it, and open the merge request yourself.

## Next

- [Workspace screen](../commands/#the-workspace-screen): run and watch workspaces from one screen.
- [Workspace files](../workspace-files/): several repositories in one workspace, and editing workspaces by hand.
- [Commands](../commands/): every command and its flags.
- Stop and remove: `zero -w app down` stops the sandbox and revokes its access (files stay; `zero -w app up` continues). `zero -w app rm` deletes the sandbox after listing work not pushed.

