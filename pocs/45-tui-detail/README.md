# PoC 45: detail view for the workspace screen

Issue #203.

## Question

Can the k9s-style workspace screen get a detail view per workspace, with tabs, a live tail of `gate.log`, a followed agent log from a child process, a typed-name remove dialog and one key map that feeds handlers, hints and help? Do all frames fit 120x30, 80x24 and 50x18? Does teatest v2 work with bubbletea v2.2.0?

## Result (2026-12-01, bubbletea v2.2.0, lipgloss v2.1.1, bubbles v2.0.0, teatest/v2 v2.0.0-20261130135922-b3a3e23c3ccb)

Yes, with fake state and a stand-in child. `run.sh`: 120 PASS, `fails: 0`. `gofmt -l` and `go vet` are clean.

| # | Question | Result |
|---|---|---|
| 1 | View stack: list -> `enter` detail -> `esc` back; crumbs `workspaces > developer > activity` | yes |
| 2 | Four tabs (Overview, Activity, Agent log, Access); `→`/`tab` next, `←`/`shift+tab` previous, `1`-`4`; one hint `←/→ 1-4 tab`; no `[` / `]` | yes |
| 3 | Header: small logo (5x3 half blocks + `Z3R0`) left, info parts with a reason, key hints; narrow windows drop keys, then logo, then the block | yes |
| 4 | Activity: live tail of `gate.log` (missing file, appends, truncation), viewport, 500-line cap, `paused` / `following`, `G`, decision as text and colour | yes |
| 5 | Agent log: child started on first open of the tab, followed into a viewport, `w` wrap; group ended (SIGTERM) on `esc` and on quit; no process left | yes |
| 6 | Remove dialog: default Cancel, `enter` on Cancel does nothing, needs the typed name, then prints `would run: zero -c NAME rm` | yes |
| 7 | One `key.Binding` map per view feeds handlers, hint line, header hints and `?` help | yes |
| 8 | Every frame fits 120x30, 80x24, 50x18; `NO_COLOR=1` frames have no escape codes | yes |
| 9 | teatest v2 with bubbletea v2.2.0 | yes |
| - | SIGKILL fallback after 2 s (child that ignores SIGTERM) | not tested |
| - | Real zero, real ssh `tail -f`, real gateway | not tested |

## Findings

- viewport (`bubbles/v2/viewport/viewport.go`): `viewport.New()` then `SetWidth`/`SetHeight` (no fields, unlike v1). `SetContentLines([]string)` sets lines; `AtBottom()`, `GotoBottom()`, `SoftWrap bool` (wrap on/off), `Update(msg) (Model, tea.Cmd)`. Without `SoftWrap`, lines wider than the view are cut with `ansi.Cut`, so colour codes survive.
- viewport keys (`viewport/keymap.go`): the default map takes `k/j/up/down`, `pgup/pgdown`, `b`, `f`, `space`, `u`, `d`, `h`, `l`. Our own keys must not collide (`d`, `f`, `b`, `h`, `l` are taken). The PoC passes only its own scroll bindings to the viewport.
- Follow pattern: keep `follow bool` in the model; after a scroll key set `follow = vp.AtBottom()`; on a new line call `GotoBottom()` only when `follow`. `SetContentLines` itself only moves the offset when it is past the end.
- `SetContentLines` keeps the slice it is given and may change it (it splits lines with `\n` in place). Pass a copy.
- key (`key/key.go`): `key.NewBinding(key.WithKeys(...), key.WithHelp(k, desc))`, `key.Matches(msg, b...)`, `SetEnabled`. help (`help/help.go`): `help.KeyMap` is `ShortHelp()` / `FullHelp()`; `ShortHelpView` and `FullHelpView` skip disabled bindings and `ShortHelpView` cuts with `…` at `SetWidth`. So enabling `w wrap` only on the Agent tab hides it from hints and help without a second list.
- help's default styles always carry colours (`DefaultStyles` uses fixed hex colours). For `NO_COLOR` the PoC sets plain `help.Styles`; lipgloss styles are built plain too. The model owns a colour flag; nothing global.
- Tail pattern: a goroutine polls the file every 100 ms with open/stat/seek/read, keeps a partial last line, starts over when size < offset (truncation), waits while the file does not exist. Lines go into a channel; a `tea.Cmd` reads one line and returns `gateLine{gen, line, ch}`; Update adds it and returns the same Cmd again. A closed channel ends the loop.
- Each detail open bumps a `gen` number; messages with an old `gen` are dropped. This stops lines of a left view from landing in the next one.
- Side effects stay out of Update: Update returns Cmds that call an `effects` interface (`Tail`, `Agent`, `Stop`). Tests use a no-op one. The runner owns the follower goroutine and the child (`Setsid`, pipe stdout/stderr, stdin `/dev/null`) and ends the group with `kill(-pgid)`.
- The agent reader goroutine must stop sending when the view is left, or it blocks for ever on the channel. A `done` channel closed by `Stop` fixes it.
- teatest v2 has no tagged release; `go get github.com/charmbracelet/x/exp/teatest/v2@main` gave the pseudo version above. Its go.mod needs bubbletea v2.0.0-rc.1; Go picks v2.2.0 and it builds and runs (`NewTestModel`, `Send`, `Type`, `WaitFor`, `FinalModel`). No replace needed.
- Tab keys: `left`/`right` are matched before any key reaches the viewport, and only the scroll bindings (`up/down/k/j/pgup/pgdown`) are passed on, so the viewport never scrolls sideways (`XOffset` stays 0, checked in `main_test.go`). The one hint `←/→ 1-4 tab` is its own `key.Binding` whose keys are built from Prev, Next and Tab, so it cannot drift; the `?` help lists Prev, Next and Tab separately. In the pty, arrows arrive as `ESC [ C` / `ESC [ D` and shift+tab as `ESC [ Z`; bubbletea v2.2.0 reads them as `right`, `left`, `shift+tab`.
- ptyrun output: the renderer only redraws changed cells, so checks must use text that is unique to the changed part (`paused (G to follow)`, not `paused`, which is also a workspace status).

## How to run

    pocs/45-tui-detail/run.sh

Builds `poc45` in a temp dir, checks frames at three sizes and with `NO_COLOR=1`, runs `go test` (incl. teatest), makes a fake state dir (`poc45 mkstate DIR`: `developer` running with `identity.id` and `forge.grant`, `cve` paused, `apps` none), drives `poc45 run DIR` through PoC 32's `ptyrun.py` while it appends to and truncates `developer/gate.log`, and checks that every agent process group is gone. One frame:

    cd pocs/45-tui-detail && go run . frame 80 24 activity

Scripts: `list help overview access activity activity-paused activity-back agent agent-wrap tabs-next tabs-prev back confirm confirm-cancel confirm-wrong confirm-typed`.

## Not tested

- SIGKILL after 2 s: the code path is there, but `child.sh` dies on SIGTERM.
- Real zero data: status here comes from a `poc.status` file, not the gateway. Header parts are fixed strings.
- Real `ssh ... tail -f` as the agent child; mouse wheel; window resize while running (only start size via pty).
- inotify instead of polling.
