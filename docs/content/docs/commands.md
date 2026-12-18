---
title: Commands
weight: 2
description: Every zero command, what it changes, and the exit codes.
---

This page is the reference for every command. The usage line is what `zero help` prints; the tables say what each command does. Examples under a table are output from a run of the current build.

```
Usage: zero [-c WORKSPACE] COMMAND [OPTIONS]      options of one command: zero COMMAND --help
       zero                                  the workspace screen
```

`zero COMMAND --help`, `zero COMMAND -h` and `zero help COMMAND` print the usage and options of one command:

```
$ zero up --help
start or continue the sandbox

Usage:
  zero up [flags]

Flags:
      --approve           accept wider rules without asking
      --docker            container tool of a new sandbox
      --docker-rootless   container tool of a new sandbox
  -h, --help              help for up
      --max-input int     size limit for input directories, MiB
      --podman            container tool of a new sandbox
      --vm                a MicroVM sandbox instead of a container

Global Flags:
  -c, --context string   workspace to act on (default: see zero help)
```

## Which workspace a command acts on

The first match wins:

1. `-c NAME` or `--context NAME`
2. the variable `ZERO_CONTEXT`
3. the only workspace that contains the current directory
4. the workspace remembered for this directory's repository

When a repository belongs to several workspaces and has no remembered choice, zero asks at a terminal which one to use. The list offers a new workspace with only this repository, and each existing workspace with its repositories. The current repository is marked `*`; `/` filters. Esc does nothing. Without a terminal zero stops and asks for `-c NAME`. Neither `-c` nor `ZERO_CONTEXT` changes the remembered choice.

Every command that acts on a workspace prints the workspace and where it came from as its first line:

```
workspace: app (flag)
```

`zero up`, `opencode`, `vscode`, `copilot`, `claude` and `run` run in a Git repository that belongs to no workspace, and create a workspace for it.

## The workspace screen

`zero` without a command opens the screen on a terminal. It has three parts:

- **Top block.** The selected workspace, zero's version, and the state of zero's parts: the sandbox service of each container tool, the helper, the AI model service, GitLab sign-in, model sign-in and the identity part. A part that is not ready shows its reason.
- **Workspace list.** One row per workspace, with status, sandbox, directories, access and rules.
- **Status line.** The result of the last action, and the keys that apply to the current view.

Cheap checks run on every reload. Sign-ins are checked in the background and kept for one minute. `?` lists each part with its full note and the command that fixes it.

| Key | Action |
|---|---|
| arrows, `j` / `k` | move; `g` first, `G` last |
| `enter` or `d` | detail view of the workspace |
| `o` | open: pick the agent or VS Code; the screen returns when it ends |
| `u` | start: the steps appear in the screen with a tick or a cross and their time |
| `s` | stop: asks first and shows the teardown steps |
| `r` | remove: asks for the name typed |
| `w` | switch the workspace remembered for this directory |
| `n` | new workspace |
| `c` | doctor: zero's checks, one line each with the fix named |
| `/` | filter |
| `:` | command: `q`, `help`, `all`, `new`, `doctor`, or a workspace name |
| `?` | help |
| `ctrl+r` | reload |
| `q` | quit |
| `esc` | clear the filter; never quits |

`ctrl+c` stops a running start. If the rules widened, press `a` to answer the question in the terminal. An empty list says to press `n`.

### The detail view

`enter` on a workspace opens its detail view. `esc` goes back to the list. The view has four tabs:

| Tab | What it shows |
|---|---|
| Overview | status, sandbox, agent, directories, rules and tools; `a` adds directories, `x` removes one |
| Activity | the live tail of the sandbox's gate log: pushes, fetches and access requests |
| Agent log | the agent's log, followed at the bottom; `w` wraps the lines |
| Access | who and what can reach the sandbox |

| Key | Action |
|---|---|
| `←` `→`, `tab` / `shift+tab`, or `1`–`4` | switch tab |
| `↑` `↓`, `j` / `k`, page up / page down | scroll the Activity and Agent log tabs |
| `G` or `end` | follow the tail again |
| `o`, `u`, `s`, `r` | the same actions as on the list |
| `?` | help |
| `q` | quit |
| `esc` | back to the list |

Piped, `zero` prints the help and exits with 2.

## Sandbox

| Command | What it does |
|---|---|
| `zero up` | starts or continues the sandbox; the first time it clones the repositories. Opens nothing |
| `zero up --approve` | accepts wider rules without the question |
| `zero up --max-input MiB` | size limit for input directories, instructions and skills (default 100) |
| `zero up --vm` | new sandbox as a MicroVM instead of a container; not with a container tool flag |
| `zero up [--podman \| --docker-rootless \| --docker]` | container tool of a new sandbox. Refused for a sandbox that already exists, including a MicroVM. An existing sandbox keeps its tool until `zero rm` |
| `zero status` | sandbox, access, rules and port forward |
| `zero stop` | ends the port forward; the sandbox keeps running |
| `zero down` | stops the sandbox and revokes its access; files stay. Not for `--vm` sandboxes |
| `zero rm [-y]` | deletes the sandbox after listing work that is not pushed; `-y` does not ask |
| `zero logs [-f]` | agent log of the sandbox; `-f` follows it |

```sh
zero status
```

```
workspace: app (flag)
sandbox zero-app: up
forward: http://127.0.0.1:42609
gitlab access: group/app, group/app2; rules: git.read, git.commit, git.push, gitlab.issue.read, gitlab.mr.read, gitlab.pipeline.read
copilot: /usr/local/bin/copilot may reach the AI model service only (zero copilot --model PROVIDER/MODEL, or the workspace's model)
claude: /usr/local/libexec/claude/node_modules/@anthropic-ai/claude-code/bin/claude.exe may reach the AI model service only (zero claude --model PROVIDER/MODEL, or the workspace's model)
push gate: on (zero/app and below)
web service: running
```

Other lines you can see there:

| Line | Meaning |
|---|---|
| `sandbox zero-app: none` and `next: zero up` | the workspace has no sandbox yet |
| `sandbox zero-app: paused` | stopped by `zero down`; `zero up` continues |
| `gitlab access: none; zero up makes a new one` | the access was revoked |
| `GitLab sign-in: none, the agent cannot push ...` | no repository of the workspace is on GitLab, or the sandbox was made without a GitLab sign-in for a self-hosted GitLab |

`ZERO_TIMING=1 zero up` prints how long each part of the start took, as `timing:` lines on the error output.

`zero up` ends with `next: zero opencode`. `zero rm` ends with `workspace NAME is kept; to delete it: zero ctx rm NAME`.

## Working with the agent

| Command | What it does |
|---|---|
| `zero opencode` | `up`, then the agent in this terminal. `--web` opens the browser, like `zero web`. Takes a container tool flag like `zero up`. Needs a terminal |
| `zero run PROMPT` | `up`, then one prompt without the UI. opencode runs inside the sandbox with its default model |
| `zero web` | the opencode web page in the browser, the same as `zero opencode --web`. Home lists one session of the workspace's first repository under "Recent sessions"; open it to work in that directory. Other repositories: "Add project" with the path `/tmp/zero/<directory>` |
| `zero vscode` | `up`, then VS Code with Remote-SSH on the sandbox. Takes a container tool flag like `zero up` |
| `zero copilot [ARG...]` | `up`, then the Copilot CLI in the sandbox, in the first repository. Arguments go to it, so put the workspace first: `zero -c app copilot -p "fix the test"`. Without a terminal it needs arguments |
| `zero claude [ARG...]` | `up`, then Claude Code in the sandbox, in the first repository. Only in a workspace that uses the [AI model service](../policy/#models-through-the-ai-model-service); it needs no Anthropic sign-in. Without a terminal it needs arguments |

**Copilot without the model service.** The Copilot CLI uses the Copilot sign-in of the host's opencode and may reach `api.githubcopilot.com` only, so its built-in GitHub tools do not connect. A sandbox created before this command existed has no Copilot CLI: run `zero rm`, then `zero up`.

**Models.** In a workspace with `models` (AI model service), `copilot` and `claude` talk to the service, need no Copilot sign-in in the sandbox and need a model: `zero copilot --model github_copilot/claude-haiku-4.5 -p "fix the test"`, or a `model:` entry for the workspace in zero's config. A container tool flag before the tool arguments picks the tool.

zero sets no model unless the workspace names one (`model:`). Without it opencode uses its own default, a free model with a daily limit; when the limit is reached it says so. `/models` in the UI lists the models and switches to one. You can also set `model` in an `opencode.json` of the repository; `zero run` uses that too. The GitHub Copilot models appear when the host's opencode had a Copilot login at the time the sandbox was created.

```sh
zero run "add a test for the parser and push"
```

On a terminal the help and the workspace table are coloured. Piped, or with `NO_COLOR` set, they are plain, with the same text and columns.

## Workspaces

| Command | What it does |
|---|---|
| `zero ui` | prints a link that works once (5 minutes) and opens a read-only page: every workspace, what its agent may reach (projects, capabilities, hosts, tools, models, instructions, skills), the push gate's decisions and the parts. Served by zero-cp on `127.0.0.1:18097`; no sandbox can reach it; it shows no access or key. With the AI model service on, its page is reached below `/litellm/ui/`; that page keeps its own login and is the one place there that can change something |
| `zero ls` | all workspaces with status, access and rules; leftovers without a workspace |
| `zero switch NAME` | remembers NAME for this directory's repository; NAME must hold it |
| `zero switch` | asks which workspace to remember; can create one for only this repository (`/` filters, Esc cancels) |
| `zero ctx` | lists workspaces with their directories (`*` remembered, `+` contains the current directory) |
| `zero ctx new NAME [PATH...]` | new workspace with these directories. The name is yours: any text up to 100 characters (quote it when it has spaces) |
| `zero ctx rename OLD NEW` | renames a workspace; its sandbox, access and state stay, also while it runs. In the workspace screen: key `e`. If you renamed a workspace in the config by hand, a start in the screen asks whether it was renamed |
| `zero ctx add [PATH...]` | adds directories to the workspace |
| `zero ctx remove [PATH...]` | removes directories from the workspace |
| `zero ctx rm [-y] NAME` | deletes the workspace and its sandbox. Also takes a name from a `leftover:` line of `zero ls` |
| `zero ctx --prompt` | prints the name of the workspace a command would act on, for a shell prompt |

`zero switch` changes only the directory's remembered workspace. It never starts or removes a sandbox.

```sh
zero ls
```

```
  WORKSPACE  STATUS   TOOL             DIRS  ACCESS       RULES
  api        none                      1     -            -
  web        running  podman           1     gitlab 35h   ok
* app        running  docker-rootless  2     gitlab 35h   ok
  notes      none                      1     -            -
legend: * marks the directory's remembered workspace
  STATUS: running, paused, none (no sandbox), unknown (sandbox service did not answer; check: zero doctor)
  TOOL: the container tool the sandbox uses; empty for a MicroVM or a new workspace
  DIRS: how many directories the workspace holds
  ACCESS: GitLab sign-in and time left; no answer: GitLab did not answer; none: no access
  RULES: ok, or changed: the .zero/policy.yaml files differ from the sandbox's rules; zero up applies them or says why not
```

The columns, read from the workspace's state or config:

- **TOOL** is empty for a MicroVM sandbox and for a workspace with no sandbox and no `runtime:` entry.
- **RULES** is `changed` when the `.zero/policy.yaml` in the directories differs from the sandbox's rules. The next `zero up` applies them or says why it cannot. It is `-` when no rules are recorded, that is, before the first sandbox.

The legend goes to the error output, so a script reads only the rows.

Leftovers without a workspace get one line each, with the command that removes them:

```
leftover: state ~/.local/state/zero/zero-left (no workspace); to remove it: zero ctx rm left
```

GitLab access without a sandbox is revoked by `zero-cp` within 10 minutes.

## Host

| Command | What it does |
|---|---|
| `sudo zero install [--user NAME] [--podman \| --docker-rootless \| --docker \| --vm] [--plain] [--identity \| --no-identity]` | sets up this computer. Every terminal run asks which sandbox services to use; flags or the recorded set preselect the answer. The flags replace the recorded set. `--plain` skips the question; later plain runs keep the recorded set. Without a terminal or a recorded set, every safe container tool found is set up. `--vm` adds the MicroVM service and needs KVM, `e2fsprogs` and `openshell-driver-vm`; include a container flag too if you want to keep that container service. `--user NAME` names the system user instead of `zero`. `--identity` turns the identity part on; `--no-identity` turns it off. Without either flag the last choice is kept. See [Getting started](../getting-started) and [Security](../security) |
| `zero tutorial [--offer \| --plain]` | six-step guided start in the screen: what zero is, the checks with their fixes, the first workspace, what the agent may do, start, and what to type next. `zero tutorial` always runs it. `--offer` asks yes, no (never ask again) or not now, unless `no` was remembered. Without a terminal, or with `--plain`, it prints the steps and asks nothing. The answer is kept in `~/.local/state/zero/tutorial` |
| `zero doctor` | checks every installed container tool and its sandbox service, the host setup, the identity part, GitLab sign-in and, in a repository, its GitLab project settings |
| `zero completion bash` | prints bash completion; load it with `source <(zero completion bash)` |
| `zero version` | prints the commit and date of this build. `zero --version` does the same |
| `zero help` | prints the usage and the command list |
| `zero help COMMAND`, `zero COMMAND --help` | prints the usage and options of one command |

A command refuses an option or argument it does not know. It names the option, lists what the command accepts and exits with 2 before it starts anything (`zero up --bogus`, for example). Two container tool flags, or a container tool flag with `--vm`, are refused the same way.

A directory whose name starts with `-` is written as `./-name`.

## Files

| Path | Content |
|---|---|
| `~/.config/zero/config.yaml` | workspaces, their directories, tools, instructions, skills and models; the AI model service |
| `~/.local/state/zero/<ID>/` | state of one workspace: access id, capabilities, push gate log `gate.log`. The ID is fixed (`z-` and 12 hex digits; `zero-<name>` for a workspace made before IDs) and also names its sandbox |
| `~/.local/state/zero/workspaces.yaml` | which ID belongs to which workspace name, and which workspace each directory remembers; written by zero only |
| `.zero/policy.yaml` in a repository | the [rules](../policy) of the project |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | done. Also `zero status` and `zero ls` when there is no sandbox |
| 1 | failed. The message says why and names the next command |
| 2 | wrong command, option or argument. Nothing ran |
