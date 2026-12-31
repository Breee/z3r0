---
title: Commands
weight: 60
description: Every zero command and its exit codes.
---

```
zero [-w NAME] COMMAND [OPTIONS]
zero COMMAND --help
```

## Which workspace a command uses

Name the workspace with `-w NAME`. It always wins and zero never asks.

Without `-w`:

- a directory that belongs to workspaces asks at a terminal which one to use, for this command only; nothing is remembered. A single match still asks. The default (Enter) is the current workspace: the one that lists this directory as its own directory. Without one, the first match is the default.
- without a terminal (scripts, agents) zero uses the current workspace if there is one, as before; otherwise it stops and names `-w NAME`.
- outside any workspace directory zero stops and names `-w NAME`.

`zero workspace ls` shows the workspaces and their directories. Every workspace command takes its workspace from `-w`; no command takes a workspace name as a plain argument (ADR 0097).

## Examples

Output of `zero` built from `main`, with a fresh HOME and runtime dir and no zero-cp running:

```
$ zero -w demo workspace create ~/src/app
$ zero workspace ls
demo                 /tmp/zh/home/src/app
$ zero workspace inspect
zero workspace inspect: name the workspace: zero -w NAME workspace inspect
$ zero -w demo workspace inspect
zero: no answer from zero-cp: zero-cp is not running on /tmp/zh/run/zero/zero-cp.sock; start it: systemctl --user start zero-cp.service
```

`zero workspace inspect` without `-w` exits 2 and names the flag. `zero -w NAME workspace inspect` talks to zero-cp over its socket; zero-cp starts with `zero up`. Without it the command fails with `zero-cp is not running` and exit 1.

## Sandbox

| Command | What it does |
|---|---|
| `zero up` | start or continue the sandbox. The first start clones the repositories |
| `zero up --approve` | accept wider rules without asking |
| `zero up --max-input MiB` | size limit for input directories (default 100) |
| `zero up --podman \| --docker-rootless \| --docker` | container tool for a new sandbox |
| `zero up --sandbox-backend podman \| docker-rootless \| docker \| vm` | backend for a new workspace; `vm` is a MicroVM. Same as `sandbox_backend:` in the workspace |
| `zero workspace inspect` | sandbox, access, rules and port forward of the workspace (`-w NAME`); `-o json\|yaml` for scripts |
| `zero down` | stop the sandbox and revoke its access; files stay; `zero up` continues |
| `zero rm [-y]` | delete the sandbox; lists unpushed work first, then asks y or n (default n); `-y` does not ask |
| `zero logs [-f]` | the agent's log; `-f` follows it |

## Working with the agent

| Command | What it does |
|---|---|
| `zero opencode` | `up`, then opencode in this terminal. `--web` opens it in the browser (a one-time link); `--tui` is the default. Runtime flags below |
| `zero run PROMPT` | `up`, then one prompt, without the UI |
| `zero vscode` | `up`, then VS Code with Remote-SSH into the sandbox. Runtime flags below |
| `zero copilot [ARG...]` | `up`, then the Copilot CLI in the first repository |
| `zero claude [ARG...]` | `up`, then Claude Code in the first repository. Needs a workspace with LiteLLM (models set) |

Runtime flags for a new sandbox, accepted by `up`, `opencode` and `vscode`:

| Flag | Meaning |
|---|---|
| `--podman` | Podman sandbox |
| `--docker-rootless` | rootless Docker sandbox |
| `--docker` | system Docker sandbox |

They only apply when the workspace is new. They cannot be combined with each other or with `--sandbox-backend`. `zero run` and `zero down` have none of them.

Arguments after `copilot` and `claude` go to the tool, so put the workspace first: `zero -w app copilot -p "fix the test"`.

The model is set by the workspace's `model:` entry. Without one: with LiteLLM set, zero names the first model the proxy lists (printed at `zero up`); without LiteLLM, opencode uses its own default.

## Workspaces

| Command | What it does |
|---|---|
| `zero ps` | all workspaces with status, access and rules; leftovers; the open merge requests that need you (failed pipeline, unresolved comments, conflicts, ready to merge), read through your `glab` sign-in on the host. `-o json\|yaml` for scripts |
| `zero workspace ls` | the workspaces and their directories. `-o json\|yaml` for scripts |
| `zero workspace create [PATH...]` | `-w NAME`: new workspace with these directories (default: here) |
| `zero workspace inspect` | `-w NAME`: sandbox, access, rules and port forward. `-o json\|yaml` for scripts |
| `zero workspace add [PATH...]` | `-w NAME`: add directories |
| `zero workspace drop [PATH...]` | `-w NAME`: take directories out of the workspace |
| `zero -w OLD workspace rename NEW` | rename; the sandbox and access stay. Also answers a rename made by hand in the config |
| `zero workspace rm [-y]` | `-w NAME`: delete the workspace and its sandbox; asks y or n (default n); `-y` does not ask |

## Config

| Command | What it does |
|---|---|
| `zero -w NAME config list` | every key of the workspace and its value. `-o json\|yaml` for scripts; `--global` for the global keys |
| `zero -w NAME config get KEY` | one key's value |
| `zero -w NAME config set KEY VALUE...` | set a key; a list key takes all its values (replaces the list) |
| `zero -w NAME config add KEY VALUE...` | add values to a list key |
| `zero -w NAME config remove KEY VALUE...` | take values out of a list key |
| `zero -w NAME config unset KEY` | remove a key |
| `zero -w NAME config edit` | open the workspace's config file in `$EDITOR`; kept only when it loads |
| `zero config edit --personal` | opens your own file (`local.yaml`) in `$EDITOR`; never a team change. `--personal` is for `edit` only |
| `zero config set --global KEY VALUE...` | the same verbs for the global keys (`litellm`). `litellm` is personal: kept in your local file, never in the team config |
| `zero config set --global mcp_tokens.<server> COMMAND` | the token command of one MCP server (ADR 0099). Personal: kept in your local file, shown as `set`, never printed |
| `zero config check` | load the whole config the way `zero up` does; prints `config ok`, or the reason and exit 1 (for example a workspace name defined in both the team config and `local.yaml`) |

Workspace keys: `capabilities`, `network.allow`, `tools`, `instructions`, `skills` (lists); `model`, `sandbox_backend`, `image` (values). A key at the wrong level is refused and the refusal names the right command. An unknown key names the nearest one.

`build` and `endpoints` are nested blocks: change them with `zero -w NAME config edit`, not `config set` (ADR 0099).

A team change opens a merge request for the team config (`~/.config/zero`) and is not live until it is merged. A team config with no `origin` remote is local only: a change is written there at once, with no merge request. A machine-local workspace is changed at once and takes effect at the next `zero up`. A workspace is machine-local when `zero up` created it in a Git repository with no workspace of its own.

```
$ zero up                                  # in a repository, as a new workspace "mine"
$ zero -w mine config set network.allow example.test
changed workspace mine (machine-local, /home/alice/.local/state/zero/local.yaml); takes effect at the next zero up
$ zero -w mine config list
network.allow      example.test
```

## Host

| Command | What it does |
|---|---|
| `sudo zero install` | set up this computer: service user, sandbox services, zero helper, shell completion (bash, zsh, fish). Options: `--podman`, `--docker-rootless`, `--docker` (container tool of new sandboxes), `--vm`, `--user NAME`, `--plain`, `--identity`, `--no-identity` |
| `sudo zero uninstall` | remove what `sudo zero install` set up: sandbox services and their service user, identity services, zero's OpenShell registrations, the uniget tools `scripts/setup.sh` installed, `/usr/local/bin/zero{,-cp}`, `/etc/zero`, zero's setup files, the shell completion scripts. Lists every sandbox on every gateway (with its workspace) and deletes them after one `yes`; unpushed work in them is lost. Your workspaces stay. Prints each removal; safe to run twice |
| `zero uninstall --purge` | also delete your workspaces (sandboxes and GitLab access, via `zero -w NAME workspace rm`), `~/.config/zero`, `~/.local/state/zero` and the input copies. Asks once. Runs without sudo for your own data; with sudo it also does the host part |
| `zero auth login [gitlab] [--hostname HOST]` | sign in to GitLab through glab; the token goes to the OS keyring. Host defaults to gitlab.com |
| `zero auth status [gitlab] [--hostname HOST]` | signed in? Prints the reason when not. Exit 1 when not signed in. `-o json\\|yaml` for scripts |
| `zero auth logout [gitlab] [--hostname HOST]` | remove the stored GitLab sign-in |
| `zero skills pull litellm --endpoint URL [--insecure-storage]` | download the skills your LiteLLM sign-in may see into `~/.local/state/zero/skills/litellm/`, one folder per skill. Needs the LiteLLM sign-in for that endpoint (`zero auth login litellm --endpoint URL`). Naming the pulled folder under `skills:` does NOT work today: `skills:` refuses any path outside the workspace's `directories:` (ADR 0049), and the pulled folder is outside them. Open, see #565. Replaces the folder only when every skill passes the checks |
| `zero doctor` | checks the sandbox services, host setup, identity, GitLab sign-in and model sign-in. Each failure names the fix |
| `zero tutorial` | guided first start in the screen. `--offer` asks first; `--plain` prints the text without the screen |
| `zero completion bash\|zsh\|fish` | the completion script for one shell, to print or source. `sudo zero install` installs all three; `sudo zero uninstall` removes them. They complete commands, flags, `-w` workspace names and arguments |
| `zero version` | build commit and date |
| `zero help [COMMAND]` | usage and options |

Unknown options and arguments are refused before anything runs. Give one backend per command: `--podman`, `--docker-rootless`, `--docker` and `--sandbox-backend` cannot be combined (`zero up --podman --sandbox-backend vm` exits 2).

## Workspace screen

Run `zero` with no command in a terminal to open the workspace screen. Piped, it prints help and exits with 2.

| Key | Action |
|---|---|
| arrows, `j` / `k` | move |
| `enter` | detail view |
| `o` | open the agent or VS Code |
| `u` | start |
| `s` | stop |
| `r` | remove the workspace and its sandbox; asks y or n (default n) |
| `n` | new workspace |
| `e` | rename the workspace; the new name is typed in the screen |
| `/` | filter |
| `?` | help |
| `q` | quit |

## Files

| Path | Content |
|---|---|
| `~/.config/zero/config.yaml` | workspaces, directories, policy (hosts, capabilities, tools), models (exact names, with LiteLLM) |
| `~/.config/zero/workspaces.d/NAME.yaml` | one workspace per file; see [Workspace files](../workspace-files) |
| `~/.local/state/zero/workspaces.yaml` | zero's name-to-ID mapping; do not edit by hand |
| `~/.local/state/zero/<ID>/` | state of one workspace, including the push gate log `gate.log` |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | done |
| 1 | failed; the message names the next command |
| 2 | wrong command, option or argument; nothing ran |

## zero ps and merge requests

`zero ps` lists, under the table, each open merge request the gate opened that
needs you. A merge request that is merged, closed or only running its pipeline is
not shown. The read goes through your `glab` sign-in on the host (ADR 0103). If
that sign-in cannot read a merge request, `zero ps` prints a warning and the
request is left out. Fix it with `zero auth login --hostname <host>`.

Example output (placeholder names; output from a live GitLab is still to be
pasted in the PR, see its PROOF section):

```
  WORKSPACE  STATUS   TOOL    DIRS  ACCESS      RULES
  developer  running  podman  2     gitlab 5d   ok

Merge requests that need you:
  developer  pipeline failed  Add the feature  https://gitlab.example.com/group/developer/-/merge_requests/24
```
