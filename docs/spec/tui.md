# Workspace screen (bare `zero`)

Status: draft, for review before the next code change. Builds on ADR 0059.

## Principles

1. One key per action, shown on screen. Keys never change meaning between screens.
2. A question that changes state is a dialog: centred, bordered, with its keys on the last line. `y` runs, `n` or `esc` cancels.
3. The screen runs `zero -c NAME <verb>` as a child and shows its steps. It never does the work itself (ADR 0059 point 5).
4. Every long wait shows that it is still working, with the elapsed time.
5. A key is offered only when it would work now. A disabled action says why.

## Keys (list)

| key | action |
|---|---|
| enter | details |
| u | start (`zero up`) |
| s | stop (dialog, then `zero pause`) |
| o | open: picker of agent or IDE (opencode, VS Code) |
| r | remove (dialog) |
| n | new workspace |
| w | switch current workspace |
| c | doctor |
| / | filter |
| : | command |
| ? | help |
| q | quit |

Free for later use: e, i, m, l, p, t, v, y. `a` (add directory), `x` (remove directory), `g` (first) are taken in other screens or the list.

## Open (`o`)

- One key. Opens a small picker dialog listing agents and IDEs: `opencode` (agent), `VS Code` (IDE). Up/down choose, enter opens, esc cancels.
- Its footer: `↑/↓ choose · enter open · esc back`, same pattern as the sandbox kind chooser.
- There is no separate `v` or `t` key.
- Not offered when the sandbox is not running; the status line says `NAME is off: start it with u`.

## Status words

- `running`, `paused` (openshell Stopped or Suspended), `off` (no sandbox; was `none`), `unknown` (gateway did not answer).
- A stopped or paused sandbox refuses `s` with `NAME is paused: nothing to stop`.

## Start view (`u`)

- Each step shows when it starts with its elapsed time while it runs.
- Between steps the view shows a spinner and `working ... Ns` (#217).
- A finished start shows `o open · enter back`. A failed start shows no next actions, only the failure and the log command.
- The create step is one blocking openshell call. Zero cannot stream its download; the view shows it running with its timer.

## Stop (`s`)

- Dialog `stop(NAME)` centred over the list. Text names what happens: sandbox stops, tool token and model key revoked, forge paused, files stay.
- `y` starts `zero -c NAME pause` in the start view. `n`, `esc`, `enter`, `q` cancel.

## Logs (`zero logs -f`, issue #204)

- Follow must end its remote `tail` when the local command ends, including on SIGKILL.
- Reference: k9s (`internal/dao/pod.go`) ties each stream to a context: every read selects on `ctx.Done()`, the stream is closed in a defer. The local side is cancelled explicitly; nothing relies on the remote side noticing.
- Proposed form: the remote command reads stdin and kills its tail when stdin closes (ssh session drop closes it).
- Status: not verified through the real command yet. Earlier process counts were invalid. Next: record the tail's pid in a file on the remote, SIGKILL the local ssh, check that pid is gone.

## Gateway per call (#205)

- Every openshell call names its gateway (`--gateway NAME` or `OPENSHELL_GATEWAY` set per child process), not a process-wide variable. About 25 call sites in `internal/sandbox/openshell/openshell.go`.

## Verified and not verified

- Verified by tests: stop dialog and refusal on paused, phase parsing, start view next actions, running timer, activity line.
- Not verified live: a real stop of a running sandbox through the TUI; a real start to the end; the open-with picker (does not exist yet); the #204 remote tail.
- Not verified: `make install` by the assistant; it needs sudo, so the user runs it.

## Open items

- Decided: `p` removed; `s` is the one stop key with its dialog.
- Decided: `o` opens the picker; no `v`, no `t`.
- Open-with picker lists only opencode and VS Code. Other agents are not planned here.
- Pending: ADR 0059 to be edited in place for the key and dialog changes.

## Gateway per sandbox (#205, #220)

- A sandbox's openshell calls go through a provider bound to its gateway: `openshell.For(gw)` returns a `Provider` whose every call passes `--gateway <gw>`.
- No process-wide `OPENSHELL_GATEWAY`. The variable is not set by zero for openshell calls.
- The `core.Runtime` interface does not change; only the place that builds the runtime for a sandbox does.
- Verified on this machine: `openshell sandbox get NAME --gateway GW` overrides `OPENSHELL_GATEWAY`; all 14 subcommands zero uses accept `--gateway`.
