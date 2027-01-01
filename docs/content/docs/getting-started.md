---
title: Getting started
weight: 30
description: "From a fresh install to an agent that works on a branch of one repository."
---

This page runs one repository through zero: a sandbox, an agent, and a branch you review. Install first ([Install](../install/)).

zero runs the agent in a sandbox on your computer. The agent gets a copy of your repository and reaches only the hosts you allow. Its work leaves the sandbox only as a `git push` to `zero/<workspace>`.

## Before you start

- A Git repository with `origin` on GitLab and at least one commit. Without a commit, run `git commit --allow-empty -m init`.
- A Git identity: `git config --global user.name` and `user.email`.
- For an HTTPS `origin`, git uses your `glab` login: `git config --global credential.https://HOST.helper '!glab auth git-credential'`.

## 1. Record the workspace and start it

```sh
cd ~/repos/app
zero workspace create app
zero -w app up
```

- `zero workspace create app` records this directory as the workspace `app`.
- `zero -w app up` creates the sandbox and clones the repository into it. It asks a few policy questions the first time; Enter keeps the safe default. `--approve` accepts the defaults without asking. See [Policy](../policy/).
- `-w NAME` picks the workspace. `zero workspace ls` lists all of them.

## 2. Start the agent

```sh
zero -w app opencode        # the agent, in this terminal
zero -w app opencode --web  # the same agent, in the browser
```

`up` only starts the sandbox. `opencode` starts the agent. The agent commits in the sandbox and pushes to `zero/app`, the only branch it can write.

## 3. Check

```sh
zero ps
zero workspace inspect app
```

`zero ps` lists the workspace as `running`, with its GitLab access and the time left. `inspect` shows the sandbox, the GitLab project the access covers and the rules.

## 4. Review the work

On your host, fetch the branch, review it and open the merge request yourself:

```sh
git fetch origin zero/app
git log --oneline origin/zero/app
```

Review the branch before you run its code: hooks, `Makefile` and tests run with your rights once you check them out.

## 5. Stop, continue, delete

```sh
zero -w app down   # stop the sandbox and revoke its access; files stay
zero -w app up     # continue later
zero workspace rm app   # delete the sandbox; lists unpushed work first
```

## Next

- [Workspace files](../workspace-files/): several repositories in one workspace, and editing the config by hand.
- [Policy](../policy/): what the agent may reach and do.
- [Commands](../commands/): every command.
