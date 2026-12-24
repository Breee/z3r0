---
title: Commands
weight: 60
description: Every zero command and its exit codes.
---

```
zero [-c WORKSPACE] COMMAND [OPTIONS]
zero COMMAND --help
```

## Which workspace a command uses

The first match wins:

1. `-c NAME` or `--context NAME`
2. the `ZERO_CONTEXT` variable
3. the only workspace that contains the current directory
4. the workspace remembered for this directory's repository

If several workspaces match and none is remembered, zero asks at a terminal. Without a terminal, use `-c NAME`.

Every command that acts on a workspace prints it as its first line, for example `workspace: app (flag)`.

## Sandbox

| Command | What it does |
|---|---|
| `zero up` | start or continue the sandbox. The first start clones the repositories |
| `zero up --approve` | accept wider rules without asking |
| `zero up --max-input MiB` | size limit for input directories (default 100) |
| `zero up --podman \| --docker-rootless \| --docker` | container tool for a new sandbox |
| `zero up --vm` | new sandbox as a MicroVM instead of a container |
| `zero status` | sandbox, access, rules and port forward |
| `zero stop` | end the port forward; the sandbox keeps running |
| `zero down` | stop the sandbox and revoke its access; files stay |
| `zero rm [-y]` | delete the sandbox; lists unpushed work first unless `-y` |
| `zero logs [-f]` | the agent's log; `-f` follows it |

## Working with the agent

| Command | What it does |
|---|---|
| `zero opencode` | `up`, then opencode in this terminal. `--web` opens the browser |
| `zero run PROMPT` | `up`, then one prompt, without the UI |
| `zero web` | opencode web page in the browser |
| `zero vscode` | `up`, then VS Code with Remote-SSH into the sandbox |
| `zero copilot [ARG...]` | `up`, then the Copilot CLI in the first repository |
| `zero claude [ARG...]` | `up`, then Claude Code in the first repository. Needs a workspace with the AI model service |

Arguments after `copilot` and `claude` go to the tool, so put the workspace first: `zero -c app copilot -p "fix the test"`.

The model is set by the workspace's `model:` entry. Without one, opencode uses its own default.

## Workspaces

| Command | What it does |
|---|---|
| `zero ls` | all workspaces with status, access and rules |
| `zero ctx` | workspaces with their directories |
| `zero ctx new NAME [PATH...]` | new workspace with these directories |
| `zero ctx rename OLD NEW` | rename; the sandbox and access stay. Also answers a rename made by hand in the config |
| `zero ctx add [PATH...]` | add directories |
| `zero ctx remove [PATH...]` | remove directories |
| `zero ctx rm [-y] NAME` | delete the workspace and its sandbox |
| `zero switch [NAME]` | remember a workspace for this directory's repository. Changes nothing else |
| `zero ui` | read-only page with every workspace and its rules, on `127.0.0.1:18097` |

## Host

| Command | What it does |
|---|---|
| `sudo zero install` | set up this computer: service user, sandbox services, zero helper. Options: `--podman`, `--docker-rootless`, `--docker`, `--vm`, `--user NAME`, `--plain`, `--identity`, `--no-identity` |
| `zero doctor` | checks the sandbox services, host setup, identity, GitLab sign-in and model sign-in. Each failure names the fix |
| `zero tutorial` | guided first start in the screen |
| `zero completion bash` | bash completion; load it with `source <(zero completion bash)` |
| `zero version` | build commit and date |
| `zero help [COMMAND]` | usage and options |

Unknown options and arguments are refused before anything runs.

## Workspace screen

Run `zero` with no command in a terminal to open the workspace screen. Piped, it prints help and exits with 2.

| Key | Action |
|---|---|
| arrows, `j` / `k` | move |
| `enter` | detail view |
| `o` | open the agent or VS Code |
| `u` | start |
| `s` | stop |
| `r` | remove, after typing the name |
| `w` | remember this workspace for the directory |
| `n` | new workspace |
| `/` | filter |
| `?` | help |
| `q` | quit |

## Files

| Path | Content |
|---|---|
| `~/.config/zero/config.yaml` | workspaces, directories, policy (hosts, capabilities, tools), models |
| `~/.config/zero/workspaces.d/NAME.yaml` | one workspace per file; see [Workspace files](../workspace-files) |
| `~/.local/state/zero/workspaces.yaml` | zero's name-to-ID mapping; do not edit by hand |
| `~/.local/state/zero/<ID>/` | state of one workspace, including the push gate log `gate.log` |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | done |
| 1 | failed; the message names the next command |
| 2 | wrong command, option or argument; nothing ran |
