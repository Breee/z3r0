# Appendix to ADR 0096: inventory and walkthroughs

Status of this file: a companion to ADR 0096 (proposed). It describes main as it is; it decides nothing. Issue #398.

Column **#401**: what the other agent's work on #401 will change. "changes" = the action moves to the API or stops running the `zero` CLI as a child; "unchanged" = stays as it is after #401.

## 1. Inventory

Verified against main's code (`cmd/zero/cli.go`, `internal/zero/*`).

### CLI commands

| Command | What it does | What it asks | What it writes | API call / operation | #401 |
|---|---|---|---|---|---|
| `up` | start or continue the sandbox | first run and widened policy (`[y/N]`; `--approve` answers yes) | sandbox, operation state | `POST /v1/workspaces/{id}/up` (operation) | unchanged |
| `opencode` (`--web`), `vscode`, `copilot`, `claude`, `run` | `up` through the API, then the tool | same as `up` | same as `up`, then attaches | `up` as above; the attach is client-side (ssh, browser, VS Code) | unchanged |
| `workspace inspect` | sandbox, access, rules, port forward | nothing | nothing | `GET /v1/workspaces/{id}/status` | unchanged |
| `logs` (`-f`) | agent log | nothing | nothing | `GET /v1/workspaces/{id}/logs` (follow polls it) | unchanged |
| `down` | stop the sandbox, revoke access | nothing | sandbox | `POST /v1/workspaces/{id}/down` (operation) | unchanged |
| `rm` | delete the sandbox | unpushed work, `[y/N]` (`-y` answers yes) | sandbox; config kept | `POST /v1/workspaces/{id}/rm` (operation) | unchanged |
| `ps` | all workspaces with status, access and rules, leftovers | nothing | nothing | `GET /v1/overview` | unchanged |
| `workspace` / `workspace ls` | list workspaces and directories | nothing | nothing | none: reads the config in process | may change (decided in #401) |
| `workspace new`, `add`, `drop` | edit the user's workspace config | nothing | config only | none: in process (ADR 0096) | unchanged |
| `workspace rename OLD NEW` | rename | nothing | ID map | `POST /v1/workspaces/{id}/rename` | unchanged |
| `workspace rm NAME` | delete sandbox, then config entry | unpushed work, `[y/N]` | sandbox (API), config (in process) | `rm` operation, then config removed | unchanged |
| `config set` | change a policy as a merge request | nothing | team config repo, MR | none: git and forge, in process | unchanged |
| `doctor` | setup check; GitLab project settings in a repo | nothing | nothing | none: in process; works with zero-cp down | unchanged |
| `install`, `uninstall`, `tutorial`, `version`, `completion` | host setup, help | install/uninstall ask as sudo flows | host | none: local only | unchanged |

### TUI actions

| Key or action | What it does | Runs | API call / operation | #401 |
|---|---|---|---|---|
| `u` start | `up` with its questions | API `up` (operation) | `POST .../up` | unchanged |
| `s` stop | stop the sandbox | API `down` | `POST .../down` | unchanged |
| `r` remove | remove sandbox after `y/N` | API `rm` | `POST .../rm` | unchanged |
| `e` rename | rename | API | `POST .../rename` | unchanged |
| `o` open (agent) | attach opencode in the terminal | `ssh -t` into the sandbox running `opencode` (agentCmd, tuirun.go), not `zero` | attach is client-side | changes |
| open VS Code | open VS Code | `code` run by the TUI after the start goes through the API (no `zero` child) | attach is client-side | changes |
| `n` new, add, drop directories | create or edit a workspace | `zero workspace new/add/drop` as a child | config only | changes |
| `c` doctor | setup check | `zero doctor` as a child | in process | changes |
| status, list, details, logs | read the screen | API reads | `GET` routes | unchanged |

## 2. Walkthroughs (local mode)

Team and remote executor are constraints only: no design yet. Every question is a client question; the API never prompts (ADR 0096).

### up
1. CLI: `SyncTeamConfig` pulls the team config; the request body is built; `PrepareImage` builds the image as the user (client side).
2. `POST /v1/workspaces/{id}/up` answers 202 with an operation.
3. Client polls `GET /v1/operations/{id}` and prints progress.
4. If the operation stops in `needs_confirmation`, the client asks; its answer goes to `POST /v1/operations/{id}/confirm`.
5. End: `succeeded` prints `next: zero opencode`; `failed` prints the error.
- Team: the team config is pulled by the client; the server must get the same config. Constraint only.
- Remote executor: image built by the client is not available to the server. Constraint only.

### approval (widened policy or first run)
1. The operation stops in `needs_confirmation` with the lines that widen (`Result.Kind` `first_run` or `widen`).
2. The client shows the lines and asks. No terminal, or no answer: no.
3. The server times out after 5 minutes (`ops.Timeout`): no.
4. `yes` covers one run only. The answer is bound to the shown policy.
- Team: approval must be a record with an owner, not a prompt. Constraint only.

### open
1. Agent commands run `up` first (approval as above), then attach.
2. Attach is client-side: check a terminal, check the sandbox is up and has a forward, then run `ssh` in the terminal.
3. The API has no `connect` route (ADR 0096).
- Remote executor: the connection is not local ssh. Constraint only.

### remove
1. `rm` operation; the server stops at `needs_confirmation` with the unpushed work.
2. Client asks `[y/N]`; `-y` answers yes; no terminal is no.
3. Sandbox removed; config entry kept (`zero workspace rm` removes it after the operation ends).
- Team: removal of shared state needs an audit record. Constraint only.

### lost connection to the service
1. The client gets `zero-cp is not running (no answer on <socket>); start it: systemctl --user start zero-cp.service`.
2. A poll that fails during an operation returns the error; the operation keeps running on the server.
3. After a zero-cp restart the operation is gone: `operation <id> is gone ...; run: zero -w NAME workspace inspect`.
4. Ctrl-C while a question is open answers no; the operation continues and ends with that answer.
- Team and remote: a lost connection to a remote server has no local socket to check. Constraint only.

### "mention on an issue ends in an MR"
- Not built. Main has no webhook, mention or issue listener.
- The nearest path that exists: an agent pushes through the gate; the gate opens the merge request for a push the forge accepted (`gateMR`, `openMR`) and records it in the workspace state.
- The mention is not in this design. It needs its own decision (an ADR) before any code.

## 3. What #401 will change

Expected (from the inventory above): since #413 the TUI runs no `zero` child. Its only child processes are the agent attach (`ssh -t` running `opencode`) and VS Code (`code`), both client-side; these stay or move as #401 decides. Not decided here: `workspace ls`, `workspace new/add/drop` (config only; ADR 0096 keeps them in process). #401 decides them.
