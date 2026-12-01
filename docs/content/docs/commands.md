---
title: Commands
weight: 2
description: Every zero command with an example.
---

```
Usage: zero [-c WORKSPACE] COMMAND [OPTIONS]
       zero                                  the workspace screen
```

## Which workspace a command acts on

The first match wins:

1. `-c NAME` or `--context NAME`
2. the variable `ZERO_CONTEXT`
3. the workspace that contains the current directory
4. the current workspace, set by `zero switch` or `zero ctx use`

Every command that acts on a workspace prints the workspace and where it came from as its first line:

```
workspace: app (flag)
```

`zero up`, `opencode`, `vscode`, `copilot`, `claude` and `run` in a git repository that belongs to no workspace create a new workspace for it.

`zero` alone, on a terminal, opens the workspace screen. Its top block shows the current workspace, zero's version and the state of zero's parts: the sandbox service per container tool, zero's helper, the AI model service, GitLab sign-in and model sign-in. Cheap checks run with every reload; sign-ins are checked in the background and kept for a minute. `?` lists each part with its full note and the command that fixes a problem. The keys are: arrows or `j`/`k` to move (`g` first, `G` last), `enter` or `o` for the agent, `v` VS Code, `u` start, `s` stop, `r` remove, `w` switch, `n` new, `d` describe, `/` filter, `:` command (`q`, `help`, `all`, `new`, or a workspace name), `?` help, `ctrl-r` reload, `q` quit, `esc` clear the filter. Press `u` to start a workspace: its steps appear inside the screen with a tick or a cross and their time; `ctrl+c` stops a running start, and if the rules widened, press `a` to answer in the terminal. An empty list says to press `n` for the first workspace. Piped, `zero` prints the help and exits with 2.

## Sandbox

| Command | What it does |
|---|---|
| `zero up` | starts or continues the sandbox, cloning the repositories the first time; opens nothing |
| `zero up --approve` | accepts wider rules without the question |
| `zero up --max-input MiB` | size limit for input directories, instructions and skills (default 100) |
| `zero up --vm` | new sandbox as a MicroVM instead of a container; not with a container tool flag |
| `zero up [--podman \| --docker-rootless \| --docker]` | chooses the container tool of a new sandbox; refused for any one that already exists, including a MicroVM sandbox. An existing sandbox keeps its tool until `zero rm` |
| `zero status` | sandbox, access, rules and port forward |
| `zero stop` | ends the port forward; the sandbox keeps running |
| `zero pause` | stops the sandbox and revokes its access; files stay. Not available for `--vm` sandboxes |
| `zero rm [-y]` | deletes the sandbox, after listing work not pushed; `-y` does not ask |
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
| `sandbox zero-app: paused` | stopped by `zero pause`; `zero up` continues |
| `gitlab access: none; zero up makes a new one` | the access was revoked |
| `GitLab sign-in: none, the agent cannot push ...` | no repository of the workspace is on GitLab, or the sandbox was created without a GitLab sign-in for a self-hosted GitLab |

`ZERO_TIMING=1 zero up` prints how long each part of the start took, as `timing:` lines on the error output.

`zero up` ends with `next: zero opencode`. `zero rm` ends with `workspace NAME is kept; to delete it: zero ctx rm NAME`.

## Working with the agent

| Command | What it does |
|---|---|
| `zero opencode` | `up`, then the agent here; `--web` opens the browser, like `zero web`; takes a container tool flag like `zero up`; needs a terminal |
| `zero run PROMPT` | `up`, then one prompt without the UI; opencode runs inside the sandbox and uses its default model |
| `zero web` | same as `zero opencode --web`: the opencode web page in the browser. Home lists one session of the workspace's first repository under "Recent sessions"; open it to work in that directory. Other repositories: "Add project" with the path `/tmp/zero/<directory>` |
| `zero vscode` | `up`, then VS Code with Remote-SSH on the sandbox; takes a container tool flag like `zero up` |
| `zero copilot [ARG...]` | `up`, then the Copilot CLI in the sandbox, in the first repository; arguments go to it, so put the workspace option first (`zero -c app copilot`), for example `zero copilot -p "fix the test"`; without a terminal it needs arguments. It uses the Copilot sign-in of the host's opencode and may reach `api.githubcopilot.com` only, so its built-in GitHub tools do not connect. A sandbox made before this command existed has no Copilot CLI: `zero rm`, then `zero up`. In a workspace with `models` (AI model service) it talks to the service instead, needs no Copilot sign-in in the sandbox and needs a model: `zero copilot --model github_copilot/claude-haiku-4.5 -p "fix the test"`, or `model:` for the workspace in zero's config. A container tool flag before the tool arguments picks the tool |
| `zero claude [ARG...]` | `up`, then Claude Code in the sandbox, in the first repository. Only in a workspace that uses the [AI model service](../policy/#models-through-the-ai-model-service): it talks to the service, with no Anthropic sign-in. Name a model: `zero claude --model github_copilot/claude-haiku-4.5 -p "fix the test"`, or `model:` for the workspace in zero's config. Arguments go to it, so the workspace is `zero -c app claude`. Without a terminal it needs arguments. A container tool flag before the tool arguments picks the tool. A sandbox made before needs `zero rm`, then `zero up` |

zero sets no model unless the workspace names one (`model:`, with the [AI model service](../policy/#models-through-the-ai-model-service)). Without it opencode starts with its own default, a free model with a daily limit; when the limit is reached it says so instead of answering. `/models` in the UI lists the models and switches to the one you pick; or set `model` in an `opencode.json` of the repository (this is also what `zero run` uses). The GitHub Copilot models are in the list when the host's opencode had a Copilot login at the time the sandbox was created.

```sh
zero run "add a test for the parser and push"
```

On a terminal the help and the workspace table are coloured; piped or with `NO_COLOR` set they are plain, with the same text and columns.

## Workspaces

| Command | What it does |
|---|---|
| `zero ui` | prints a link that works once (5 minutes) and opens a read-only page in the browser: every workspace, what its agent may reach (projects, capabilities, hosts, tools, models, instructions, skills), the push gate's decisions, the parts. Served by zero-cp on `127.0.0.1:18097`; no sandbox can reach it; it changes nothing and shows no access or key. With the AI model service on, its own page is reached through here below `/litellm/ui/`; that page keeps its own login and is the one place there that can change something |
| `zero ls` | all workspaces with status, access and rules; leftovers without a workspace |
| `zero switch NAME` | makes NAME the current workspace |
| `zero switch` | the same, picked from the list (up/down or j/k, enter, q) |
| `zero ctx` | lists workspaces with their directories (`*` current, `+` contains the current directory) |
| `zero ctx use NAME` | same as `zero switch NAME` |
| `zero ctx new NAME [PATH...]` | new workspace with these directories |
| `zero ctx add [PATH...]` | adds directories to the workspace |
| `zero ctx remove [PATH...]` | removes directories from the workspace |
| `zero ctx rm [-y] NAME` | deletes the workspace and its sandbox; also takes a name from a `leftover:` line of `zero ls` |
| `zero ctx --prompt` | prints the name of the workspace a command would act on, for a shell prompt |

```sh
zero ls
```

```
  WORKSPACE  STATUS   TOOL             DIRS  ACCESS       RULES
  api        none                      1     -            -
  web        running  podman           1     gitlab 35h   ok
* app        running  docker-rootless  2     gitlab 35h   ok
  notes      none                      1     -            -
legend: * marks the current workspace
  STATUS: running, paused, none (no sandbox), unknown (sandbox service did not answer; check: zero doctor)
  TOOL: the container tool the sandbox uses; empty for a MicroVM or a new workspace
  DIRS: how many directories the workspace holds
  ACCESS: GitLab sign-in and time left; no answer: GitLab did not answer; none: no access
  RULES: ok, or changed: the .zero/policy.yaml files differ from the sandbox's rules; zero up applies them or says why not
```

`TOOL` comes from the workspace's state or config, empty for a MicroVM sandbox and for a workspace with no sandbox and no `runtime:` entry in its config. `RULES` is `changed` when the `.zero/policy.yaml` in the directories differs from the sandbox's rules; the next `zero up` applies them or says why it cannot; `-` when no rules are recorded (no sandbox yet). The legend goes to the error output, so a script reads rows only.

What is left over without a workspace gets a line each, with the command that removes it:

```
leftover: state ~/.local/state/zero/zero-left (no workspace); to remove it: zero ctx rm left
```

GitLab access without a sandbox is revoked by `zero-cp` within 10 minutes.

`zero switch` only changes the current workspace. It never starts or removes a sandbox.

## Host

| Command | What it does |
|---|---|
| `sudo zero install [--user NAME] [--podman \| --docker-rootless \| --docker] [--plain] [--identity \| --no-identity]` | set up this computer (sudo). On a first install on a terminal it asks which container tools to set up; the flags replace the set and skip the screen, later runs keep the recorded set, and without a terminal or a recorded set every safe container tool found is set up. With a container tool flag or `--plain` there is no screen and no question: plain lines, for scripts. `--user NAME` names the system user instead of `zero`. `--identity` turns the identity part on: each sandbox gets an identity of its own, and its AI model key and GitLab access are handed out for that identity instead of being stored in the sandbox service (see [Security](../security)); `--no-identity` turns it off, and without either flag the last choice is kept. Sets up one sandbox service per container tool and `zero-cp`; when setup ran in the screen it then offers the guided start; see [Getting started](../getting-started) |
| `zero tutorial [--offer \| --plain]` | six-step guided start in the screen: what zero is, checks with their fixes, the first workspace, what the agent may do, start, what to type next. `zero tutorial` always runs it; `--offer` asks yes / no (never ask again) / not now first, unless a remembered `no` (then it does nothing), while a remembered `done` still shows the offer; without a terminal, or with `--plain`, it prints the steps and asks nothing. It is offered after setup on a terminal and by a bare `zero` on a login that has not answered; `no` is kept in `~/.local/state/zero/tutorial` |
| `zero doctor` | checks every installed container tool and its sandbox service, the host setup, the identity part, GitLab sign-in and, inside a repository, its GitLab project settings |
| `zero completion bash` | prints bash completion: `source <(zero completion bash)` |
| `zero version` | prints the commit and date this build was made from; `zero --version` does the same |
| `zero help` | prints this text: the usage and the command list |

A command refuses an option or argument it does not know, and exits with 2 before it starts anything. It names the option and lists what the command accepts (`zero up --bogus`, for example). Two container tool flags, or a container tool flag with `--vm`, are refused the same way.

A directory whose name starts with `-` is written as `./-name`.

## Files

| Path | Content |
|---|---|
| `~/.config/zero/config.yaml` | workspaces, their directories, tools, instructions, skills and models, the AI model service, the current workspace |
| `~/.local/state/zero/zero-<name>/` | state of one sandbox (access id, capabilities, push gate log `gate.log`) |
| `.zero/policy.yaml` in a repository | [rules](../policy) of the project |

## Exit codes

| Code | Meaning |
|---|---|
| 0 | done; also `zero status` and `zero ls` when there is no sandbox |
| 1 | failed; the message says why and names the next command |
| 2 | wrong command, option or argument; nothing ran |
