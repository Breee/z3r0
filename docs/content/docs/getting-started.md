---
title: Getting started
weight: 30
description: "Take one repository from a fresh install to an agent working on a branch."
---

This page takes one Git repository through the whole flow: start the sandbox, let the agent work, and review what it pushed. [Install](../install/) comes first.

```mermaid
flowchart LR
    up[zero up] --> agent[zero opencode]
    agent --> push[git push zero/NAME]
    push --> review[you fetch, review, open the MR]
```

## 1. Start the sandbox

Go to a Git repository that has a GitLab `origin`:

```sh
cd ~/repos/app
zero up
```

zero creates a workspace named after the directory, a sandbox `zero-app`, clones the repository into it, and creates the agent's GitLab access.

No GitLab `origin` yet? `zero doctor` reports it, and the agent cannot push. Add the remote, then recreate the sandbox if one exists:

```sh
git remote add origin URL
zero rm     # only if a sandbox already exists for this directory
zero up
```

## 2. Accept the first-run policy

If the workspace has no `policy:` block yet, zero asks two things:

- which package hosts the agent may reach. zero finds them from files such as `go.mod` or `package.json`.
- what the agent may do. Reading, committing and pushing are on. Running CI (`ci.run`) and creating merge requests (`gitlab.mr.create`) are off.

Enter on each question keeps the safe default. zero writes the `policy:` block into the workspace's config when you confirm. Without a terminal, or with `--approve`, zero uses the defaults and asks nothing. The rules are in [Policy](../policy/).

## 3. Open the agent

```sh
zero opencode   # opencode in this terminal, running inside the sandbox
zero web        # opencode in the browser
zero vscode     # VS Code connected to the sandbox
```

## 4. Review the branch

The agent commits in the sandbox and pushes to `zero/app`. On the host, fetch that branch, review it, and open the merge request yourself.

## Next

- [Workspace screen](../commands/#the-workspace-screen): run and watch workspaces from one screen.
- [Workspace files](../workspace-files/): several repositories in one workspace, and editing workspaces by hand.
- [Commands](../commands/): every command and its flags.
- [Stop and remove](../commands/): `zero down` and `zero rm`.
