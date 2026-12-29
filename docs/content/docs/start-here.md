---
title: Start here
weight: 10
description: "The smallest working setup: one sandbox that runs opencode, and nothing else."
---

zero runs a coding agent in a sandbox on your computer. The agent works on a copy of your code inside the sandbox. It cannot reach your files or the internet beyond the hosts you allow. Your work leaves the sandbox only as a `git push` to a branch, which you review.

This page is the smallest working setup. Read it once, then follow the other pages in order.

## What you get

```mermaid
flowchart LR
    you[You] -->|zero up| zero[zero]
    zero --> sandbox[Sandbox]
    sandbox --> opencode[opencode agent]
    opencode -->|git push| branch[branch zero/NAME]
```

- **Sandbox**: an isolated environment with a copy of your project.
- **opencode**: the coding agent that runs inside the sandbox.
- **Branch**: the only way work leaves the sandbox.

## The minimum

1. [Install](../install/): the tools zero needs and one sandbox provider.
2. Go to the project you want the agent to work on.
3. Run:

```sh
zero up
zero opencode
```

zero creates the sandbox and copies the project in. To start the agent, run `zero opencode` (or `zero opencode --web` for the browser). `zero up` only starts the sandbox.

## Next

- [Getting started](../getting-started/): the first workspace in detail, and the workspace screen.
- [Workspace files](../workspace-files/): keep workspaces in YAML files you can edit.
