# Spec: everyday CLI

Status: draft (#185). PoC 31. ADR 0058. Runtime per workspace: #180. Styled output everywhere: #181.

## 1. What is typed

| Typed | Does |
|---|---|
| `zero` | On a terminal: the workspace screen (section 3). Not a terminal: help, exit 2. |
| `zero opencode`, `zero vscode`, `zero claude`, `zero copilot` | Sandbox up, agent open. The everyday command. |
| `zero up` | Prepares the sandbox, opens nothing. For scripts and warm-up. |
| `zero ps`, `zero down`, `zero rm`, `zero doctor`, ... | Unchanged, except `zero ps` lists the open merge requests that need you (ADR 0103): read on the host through the existing `glab` sign-in, no new credential, never in the sandbox. |
| `zero config list\|get\|set\|unset\|add\|remove\|edit\|check` | The keys of a workspace (`-w NAME`) or `--global`; a team change opens a merge request (ADR 0089, ADR 0099). |

Rules:

- One spelling per action. There is no `zero up --opencode`.
- The workspace comes from `-w NAME`. Without it, a directory in workspaces asks at a terminal (this command only, nothing remembered); without a terminal or outside any workspace directory the command stops and names `-w NAME` (ADR 0083).
- A second run asks nothing.
- The identity part is opt-in: `sudo zero install --identity` adds SPIRE and makes the gate hold each sandbox's forge token; without it zero keeps the old stored credentials path.

`up`, `opencode`, `vscode`, `copilot`, `claude` and `run` take one of `--podman`, `--docker-rootless` or `--docker` for the runtime of a new workspace, which is kept until `zero rm` (#180); for `run` the flag is read only before the first word of the prompt. `web` takes no runtime flag (use `opencode --web`). `--sandbox-backend` takes one of `podman`, `docker-rootless`, `docker` or `vm`; `--vm` is removed. Two backend flags, or a backend flag with `Z3R0_DRIVER=vm`, are errors with exit 2. `zero install` takes the same flags to choose which runtimes to set up; on a terminal the first `sudo zero install` shows a screen with the runtimes found: space ticks, enter sets them up, esc cancels; the same screen then shows each step of the setup with a tick, and ends with what to type next; without a terminal it keeps the recorded set, else sets up every safe runtime found.

On a terminal the help, `zero ps` and the workspace picker are coloured: headings and the current workspace bold, command names cyan, the status green (running), yellow (paused) or faint. The web UI colours the status the same way. Piped, with `NO_COLOR` set or with `TERM=dumb` the same text comes without colour; words, columns and exit codes are the same in both forms.

### 1.1 Config keys

`zero config` reads and changes the keys of zero's config (ADR 0099). One key table drives every verb. A key is a workspace key (`-w NAME`, or the workspace the directory is in) or a global key (`--global`).

| Level | Keys | Kind |
|---|---|---|
| workspace | `capabilities`, `network.allow`, `tools`, `instructions`, `skills` | list |
| workspace | `model`, `sandbox_backend`, `image` | value |
| global | `providers`, `litellm` | list, value |
| global (`set --global` only; `--personal` is for `edit` only) | `provider_keys.<provider>` | a command that prints the key; personal (local.yaml), set only, never shown |

Verbs: a `set KEY` with no value is an error; use `unset KEY` to clear. `list` (all keys, or `-o json|yaml`), `get KEY`, `set KEY VALUE...` (replaces a list or sets a value), `unset KEY`, `add KEY VALUE...` and `remove KEY VALUE...` (lists only), `edit` (opens the file in `$EDITOR`; the result is kept only when the config loads). `check` (no argument; loads the whole config as `zero up` does, prints `config ok` or the reason with exit 1).

Refused, with nothing changed: an unknown key (the nearest key is named), a key at the wrong level (the right command is named), `add` or `remove` on a value, a value the key does not take, a directory in several workspaces without a terminal (`-w NAME` is named). Reads in such a directory use the workspace the directory is in and print its name.

A change to the team config (`config.yaml`, `workspaces.d/`, and every global key) is made on its own branch `zero/config-<user>-<date>`, committed, pushed, and offered as a merge request into `main` (ADR 0089). zero prints the merge request URL. The change is not live for the team until that merge request is merged. zero never pushes to `main` and never merges. A machine-local workspace (`local.yaml`) is changed at once; it takes effect at the next `zero up`. A widening of `capabilities` or `network.allow` is asked at that `up` (default No). `provider_keys` is personal: it is written to `local.yaml` only.

Refused, with nothing changed: a pull that conflicts or fails (zero prints the `git rebase` commands to run by hand), a rebase in progress, local changes in the repo, a secret in the change, a file other than `config.yaml`, `.gitignore` or `workspaces.d/*.yaml` in the repo. Backups such as `config.yaml.bak-*` are never committed.

## 2. First run

A first run is: the sandbox does not exist yet and the workspace has no `policy:` block in zero's config (ADR 0082).

On a terminal (stdin and stderr), without `--approve`, zero asks once per workspace:

1. **Hosts.** Presets found in the repo directories that have no policy file, selected by default:

   | File | Preset | Hosts |
   |---|---|---|
   | `go.mod` | Go modules | `proxy.golang.org`, `sum.golang.org` |
   | `package.json` | npm | `registry.npmjs.org` |
   | `requirements.txt`, `pyproject.toml` | Python | `pypi.org`, `files.pythonhosted.org` |
   | `Cargo.toml` | Rust | `crates.io`, `index.crates.io`, `static.crates.io` |

   The forge host is never offered (the forge rule covers it). No preset found: the question is skipped.
2. **Permissions.** The default set is selected: `git.read`, `git.commit`, `git.push`, `gitlab.issue.read`, `gitlab.mr.read`, `gitlab.pipeline.read`. Off and explained: `ci.run` (pipelines run for the agent's branch, ADR 0035), `gitlab.mr.create` (needs `ci.run`, ADR 0044).
3. **Confirm.** zero shows the policy of the workspace as it will be and asks to write it.

Yes: the shown policy is written into the workspace's `policy:` block in `~/.config/zero/config.yaml`, and this answer is the approval of the policy that was shown, and of nothing beyond it. Anything wider later still asks `approve?`. No: nothing is written, the default policy applies, the sandbox starts. Esc or Ctrl+C: nothing is written, the command stops.

Enter on every question keeps the defaults.

Not a terminal, or `--approve`: no questions, behaviour as before.

Every option carries one line that says what it allows (the same text in the terminal form and in the workspace screen; the guide's policy page describes each permission in more words).

From the workspace screen (section 3) the questions are a view of the screen, titled `first run(NAME)`: one list of checkboxes (hosts, then permissions), `space` toggles, `enter` shows the files that will be written, `enter` again writes them and starts, `esc` goes back a step and writes nothing. The top block is hidden to make room: a repository with one package source fits an 80x24 window, longer lists and smaller windows scroll. A preview longer than the window is paged with `enter`; it is written only once its end was shown. The yes covers only the policy shown and reaches only the command the screen starts next (inside the process, or in the environment of the `up` it starts); nothing is stored. With the gateway unreachable (status `unknown`) the screen does not ask; the started command asks in the terminal form.

The terminal form sets the height of each question itself (caveat C63).

## 3. Workspace screen

`zero` on a terminal opens a full-screen view in the style of k9s (ADR 0059). Without a terminal it prints the help and exits with 2.

- Top: the current workspace, zero's version and the state of zero's parts in plain words and colour: sandbox service per installed container tool (`ready` / `not answering`), zero's helper (`running` / `not running`), AI model service (`ready` / `not answering` / `off`), GitLab sign-in (`signed in` / `not signed in`) and model sign-in (`ok` / `missing` / `not needed`). A problem is red with a short reason, off and unknown are grey; before a sign-in answer the word is `…`. Parts fill two columns beside the keys and the logo. Narrow windows drop the keys first (below 100 columns), then the logo (below 80), then show one short `parts: N ok, M problem` summary instead (below 64); below 16 rows the whole top is hidden. `?` lists every part with its full note and the command that fixes a problem.
- Middle: a framed table `NAME STATUS DIRS ACCESS RULES`, with a short legend as its last line; titled `workspaces(all)[N]` or `workspaces(/FILTER)[N]`. The current workspace is marked `*` and selected at the start. An empty list says how to add the first workspace (`n`).
- Bottom: one line with the result of the last action, or a warning.

The table loads in the background and reloads every 5 seconds and after each action; the selection stays on the same workspace.

| Key | Does |
|---|---|
| `↑` `↓` `j` `k`, `g` `G` | Move; first, last |
| `enter`, `o` | Leaves the screen and runs `zero -w NAME opencode` |
| `v` | Leaves the screen and runs `zero -w NAME vscode` |
| `u` | Starts the workspace inside the screen: the child runs without a terminal and the screen shows each step as it is reported, with a tick or a cross and its time, plus the last output lines wrapped to the window. `ctrl+c` stops a running start (SIGTERM, then SIGKILL after two seconds) and leaves the view; on a finished start it leaves the view like `enter`. `enter` closes a finished start and goes back to a freshly loaded list. If the rules widened, `a` asks in the terminal |
| `enter`, `o`, `v`, `u` on a new workspace | A workspace without a sandbox whose repo directory has no policy file: the first run (section 2) opens first |
| `s` | `zero -w NAME stop`, back to the screen |
| `r` | `zero -w NAME rm` (asks as `zero rm` does), back to the screen |
| `n` | New workspace: name and directory, then back to the screen |
| `d` | Describe: status, access, rules, model, directories, permissions, allowed hosts, tools, models |
| `/` | Filter by name; `esc` clears it |
| `:` | Command: `q`, `help`, `all`, `new`, or a workspace name to jump to |
| `?` | Help |
| `w` | Remember this workspace for the directory |
| `ctrl-r` | Reload now |
| `q`, `ctrl+c` | Quit |
| `esc` | Leaves a view or a prompt; on the table it clears the filter, it does not quit |

The screen runs the same commands a person would type and adds no flags. For a start it reads the child's plain lines so it can show the steps; stop and remove still hand over the terminal, and a failed one shows its last line at the bottom.

## 4. Who owns which config

| File | Owner | Holds |
|---|---|---|
| `~/.config/zero/config.yaml` | The person | Workspaces (sets of directories), the `policy:` block (hosts, capabilities, tools), model |

A repo's own `.zero/policy.yaml` is not read; `zero up` refuses to start while one is present (ADR 0082).

- No credentials in either file.
- The policy of a workspace is the workspace's own `policy:` block (ADR 0082). There is no union of its repo directories' policies.
- The repo file is untrusted input: the agent can edit it. A change that widens the policy takes effect only after approval on the host (`zero up` asks; `--approve` for scripts).

## 5. Guided start

Status: accepted 2026-11-29 (#193, ADR 0065).

A person who has never used zero gets from `sudo zero install` to a running agent without leaving zero's screen and without reading the guide.

**Offered, not forced.** zero asks "Do you want a short guided start?" with three answers: yes, no, not now.

- It asks when setup ends on a terminal, and at the first `zero` without a command of a login that has not answered yet.
- No is remembered in the login's state (`tutorial` under zero's state directory) and zero never asks again; yes is remembered as `done` (seen once is enough). Not now asks again next time.
- `zero tutorial` always runs the steps, whatever was answered. It is named in `zero help` and in the screen's help. `zero tutorial --offer` shows the offer first unless the remembered answer is `no`, in which case it does nothing and returns quietly; a remembered `done` still shows the offer.
- Without a terminal or with `--plain`, zero asks nothing and prints the six steps; runtime flags are refused.

**After setup.** Setup runs as root. When it ends well and the screen was used, enter goes on as the login user (`sudo -u LOGIN -H EXE tutorial --offer`, terminal attached); the screen never runs as root. If that fails, the screen says: Next: type zero.

**Steps.** Each step is one view in the screen's look. Enter goes on, esc goes back, q leaves; leaving loses nothing.

| Step | What it shows |
|---|---|
| 1. What zero is | Two sentences: zero runs one coding agent per workspace inside a locked sandbox; the agent reaches only what you allow and pushes only to `zero/...`. |
| 2. Checks | One line each, green or red, with the command that fixes a red one: sandbox service per container tool, zero's helper, the AI model service, GitLab sign-in, model sign-in. `r` checks again. Red does not block going on; the step says what will not work. |
| 3. First workspace | The current Git repository, with its GitLab origin or the plain note that the agent cannot push. Existing workspaces are listed for `j`/`k`. Else: go to a Git repository and run `zero tutorial`, or press `n` in the workspace screen. |
| 4. What the agent may do | Plain words: the next start asks which package sites and permissions the agent gets. The first-run view of section 2 asks this at the start of `zero up`; the guide does not duplicate it. |
| 5. Start | Enter hands over to the normal command (`zero -w NAME up`, or `zero up` for the current directory) and ends the guide; the first-run questions are asked there. It has no timed steps of its own. The timed steps in the screen come from `u` in section 3, not from the guide. |
| 6. Next | Commands: `zero`, `zero opencode`, `zero down`, `zero rm`, `zero tutorial`; the agent's branch `zero/...` is reviewed and merged by the person. Enter ends and remembers `done`. |

Steps 4 to 6 were built as in the table: the guide explains and hands over instead of repeating the first-run view or running the start itself.

**Top block of the workspace screen.** It shows the state of zero's parts in plain words and colour: sandbox service per container tool, zero's helper, model service, GitLab sign-in, model sign-in. Cheap checks run with every reload; sign-in checks run in the background and are kept for a minute.

**Progress.** `u` in the workspace screen starts the workspace inside the screen: one line per step with a tick or a cross and its time, the last output lines below, and a key line. The child has no terminal and the screen never adds an approval flag. `ctrl+c` stops the child's process group (SIGTERM, then SIGKILL after two seconds) and leaves the view; `enter` closes a finished start. Leaving the screen stops and waits for a start that is still running. If the output says the rules widened, the screen shows the lines the command printed and offers `a approve in the terminal`: `a` runs `zero -w NAME up` with the terminal attached, where a person answers the question. Lines too long for the window wrap.

**Words.** zero's screens, messages and help say: container tool (not runtime), sandbox service (not gateway), GitLab sign-in (not forge login), access (not token), rules (not policy), AI model service (not model proxy). Config keys, flags and file names keep their names.

**Without the screen.** Every step has a command: `zero doctor`, `zero -w NAME workspace create`, `zero up --approve`, `zero opencode`. Their output is plain lines.
