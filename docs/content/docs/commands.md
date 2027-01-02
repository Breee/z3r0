---
title: Commands
weight: 60
description: "Every zero command: what it does, its options and its exit codes."
---

```
zero [-w NAME] COMMAND [OPTIONS]
zero COMMAND --help
zero help
```

Run `zero` with no command in a terminal to open the workspace screen. Piped, `zero` prints help and exits 2.

## Which workspace

`-w NAME` picks the workspace, and zero never asks when you give it. Without `-w`:

- In a directory that belongs to workspaces, zero asks at a terminal which one to use, for this command only. Enter takes the workspace that lists this directory as its own.
- Without a terminal (scripts, agents), zero uses the current workspace if there is one. Otherwise it stops and names `-w NAME`.

`zero workspace ls` lists the workspaces and their directories.

`zero ps` also lists the open merge requests that need you (failed pipeline, unresolved comments, conflicts, ready to merge), read through your `glab` sign-in on the host. A merge request that is merged, closed or only running its pipeline is left out. If that sign-in cannot read a merge request, `zero ps` prints a warning and leaves it out; fix it with `zero auth login --hostname HOST`.

## Sandbox

| Command | What it does |
|---|---|
| `zero up` | start or continue the sandbox. The first start clones the repositories |
| `zero up --approve` | accept wider rules without asking |
| `zero up --max-input MiB` | size limit for input directories |
| `zero up --podman` / `--docker-rootless` / `--docker` | container tool for a new sandbox |
| `zero up --sandbox-backend NAME` | `podman`, `docker-rootless`, `docker` or `vm`, for a new workspace |
| `zero down` | stop the sandbox and revoke its access; files stay |
| `zero rm [-y]` | delete the sandbox. Lists unpushed work, then asks y or n (default n); `-y` does not ask |
| `zero logs [-f]` | the agent's log; `-f` follows it |
| `zero workspace inspect` | sandbox, access, rules and port forward; `-o json\|yaml` for scripts |

## The agent

| Command | What it does |
|---|---|
| `zero opencode` | `up`, then opencode in this terminal. `--web` opens it in the browser |
| `zero run PROMPT` | `up`, then one prompt, without the UI |
| `zero vscode` | `up`, then VS Code on the sandbox |
| `zero copilot [ARG...]` | `up`, then the Copilot CLI in the first repository |
| `zero claude [ARG...]` | `up`, then Claude Code in the first repository. Needs LiteLLM models |

`opencode`, `vscode` and `up` also take `--podman`, `--docker-rootless`, `--docker` and `--sandbox-backend` for a new workspace. Give one of them per command.

Arguments after `copilot` and `claude` go to the tool. Put the workspace first: `zero -w app copilot -p "fix the test"`.

## Workspaces

| Command | What it does |
|---|---|
| `zero ps` | every workspace with status, access and rules; open merge requests that need you. `-o json\|yaml` for scripts |
| `zero workspace ls` | workspaces and their directories. `-o json\|yaml` |
| `zero workspace create NAME [PATH...]` | new workspace with these directories (default: here) |
| `zero workspace inspect NAME` | sandbox, access, rules and port forward. `-o json\|yaml` |
| `zero workspace add NAME [PATH...]` | add directories |
| `zero workspace drop NAME [PATH...]` | take directories out |
| `zero workspace rename OLD NEW` | rename; the sandbox and access stay |
| `zero workspace rm NAME [-y]` | delete the workspace and its sandbox; asks y or n (default n) |

## Config

| Command | What it does |
|---|---|
| `zero -w NAME config list` | every key of the workspace and its value. `-o json\|yaml` |
| `zero -w NAME config get KEY` | one value |
| `zero -w NAME config set KEY VALUE...` | set a key; a list key takes all its values |
| `zero -w NAME config add KEY VALUE...` | add values to a list key |
| `zero -w NAME config remove KEY VALUE...` | take values out of a list key |
| `zero -w NAME config unset KEY` | remove a key |
| `zero -w NAME config edit` | open the workspace's config in `$EDITOR` |
| `zero config set --global KEY VALUE` | a global key (`litellm`); kept in your local file |
| `zero config check` | load the whole config as `zero up` does; prints `config ok` or the reason |

`--global` also works with `list` and `edit`. `config edit --personal` opens your own file (`local.yaml`).

A change to the team config (`~/.config/zero`) opens a merge request for it and is live only after the merge. A workspace kept on this machine changes at once and takes effect at the next `up`.

## This machine

| Command | What it does |
|---|---|
| `sudo zero install` | set up this computer: service user, sandbox services, `zero-cp`, shell completion. Options: `--podman`, `--docker-rootless`, `--docker`, `--vm`, `--identity`, `--no-identity`, `--user NAME`, `--plain` |
| `sudo zero uninstall` | remove what install set up. Lists every sandbox and deletes them after one `yes` |
| `zero uninstall --purge` | also delete your workspaces, `~/.config/zero` and `~/.local/state/zero` |
| `zero auth login [gitlab\|litellm]` | sign in. GitLab uses `--hostname HOST`: glab first (skipped when signed in), then the MCP sign-in (ADR 0110, scope `mcp`, browser on `127.0.0.1`; paste the address if the browser cannot reach it). LiteLLM uses `--endpoint URL` |
| `zero auth token [--hostname HOST]` | print a fresh GitLab MCP access token for the `mcp_tokens` hook (refreshes under lock; never glab\x27s token) |
| `zero auth status` / `zero auth logout` | show or remove both GitLab sign-ins (glab and MCP). `status` names each missing one and exits 1 |
| `zero skills pull litellm --endpoint URL [--insecure-storage]` | download the skills your LiteLLM sign-in may see into `~/.local/state/zero/skills/litellm/`, one folder per skill. Needs the LiteLLM sign-in for that endpoint (`zero auth login litellm --endpoint URL`). Naming the pulled folder under `skills:` does NOT work today: `skills:` refuses any path outside the workspace's `directories:`, and the pulled folder is outside them. This is open. Replaces the folder only when every skill passes the checks |
| `zero doctor` | checks the sandbox services, host setup, identity and sign-ins. Each failure names the fix |
| `zero tutorial` | a guided first start in the screen. `--plain` prints the text |
| `zero completion bash\|zsh\|fish` | the completion script for one shell |
| `zero version` | build commit and date |
| `zero help [COMMAND]` | usage |

## Screen keys

| Key | Action |
|---|---|
| arrows, `j` / `k` | move |
| `enter` | detail view |
| `o` | open the agent or VS Code |
| `u` / `s` | start / stop |
| `r` | remove the workspace and its sandbox |
| `n` / `e` | new workspace / rename |
| `/` | filter |
| `?` | help |
| `q` | quit |

## Files

| Path | Content |
|---|---|
| `~/.config/zero/config.yaml` | workspaces, directories and policy |
| `~/.config/zero/workspaces.d/NAME.yaml` | one workspace per file ([Workspace files](../workspace-files/)) |
| `~/.local/state/zero/workspaces.yaml` | zero's name-to-ID mapping. Do not edit |
| `~/.local/state/zero/<ID>/gate.log` | the push gate's log for one workspace |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | done |
| 1 | failed; the message names the next command |
| 2 | wrong command, option or argument; nothing ran |
