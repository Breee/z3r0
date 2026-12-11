---
status: accepted
date: 2026-12-08
deciders: bree
requirements: [Z-INV-1]
---

# 0071 — The screen is the main interface for managing workspaces

Amends 0059.

## Context

ADR 0059 gave bare `zero` a k9s-style workspace screen. Its actions ran the normal commands, and some of them left the screen. Issues #203 and #210 showed that a user still needs the CLI for most daily work: the screen could not show a workspace's logs, could not run the common actions with a confirmation, and could not work when zero-cp was down. The user decided on 2026-12-01 that the screen is the normal way to manage workspaces, and that it reads zero's state directly.

## Decision

1. The screen is the normal way to manage workspaces. The CLI commands stay; the screen does not replace them.
2. Views sit on a stack. The header shows the crumbs, for example `workspaces > developer > overview`. `esc` goes one view back. `esc` at the top list does not quit.
3. `enter` on a workspace opens its detail view. `o` opens a picker of agent or IDE (in the code: opencode, VS Code; see `tuiopen.go`). The picker hands the terminal to the chosen tool and returns to the same view when it ends.
4. The detail view has four tabs, in this order: Overview, Activity (the live tail of `gate.log`), Agent log (the agent's log, followed only at the bottom), and Access. Tabs switch with `←`/`→`, `tab`/`shift+tab`, or `1`–`4`. No `[`/`]` keys.
5. Each view has one key map. The key handler and the `?` help both read from it, so a key that works is always listed, and a key that is listed works.
6. Actions run in the background inside the screen: stop, pause, switch, remove, approve, open in VS Code, add and remove a directory, new workspace, doctor. The steps of a running action are shown in its start view.
7. Destructive actions ask first. The default answer is Cancel. Remove needs the workspace name typed. Stop shows its teardown steps before it runs.
8. The screen reads zero's state directly, not through the zero-cp API. It works when zero-cp is down; the screen does not call the zero-cp API for its data.
9. Live data goes goroutine → channel → command. The buffer per followed file is capped at 500 lines.
10. The sign-in checks run in a background command. Their result is cached for one minute. Until the answer comes, the part shows `…`.
11. Parts show their state as text as well as colour. A bad part shows the reason and the fix. `NO_COLOR` wins over the colour of the terminal.
12. The logo stays small, at the top left. The header block has the info columns of the parts, like k9s.
13. Layout under a narrow window: the key hints go first, then the logo, then the header block, which becomes one summary line. This is the order in `header()` in `internal/zero/tui.go` and in ADR 0059 point 2.
14. Render tests run at 120x30, 80x24 and 50x18 (`tuidetail_test.go`, `tuirun_test.go`). The start view is checked at 80x24 and 50x18 (`tuistart_test.go`). Nothing is wider than the window.

## Consequences

- One key map per view is the source for the handler, the hints, and the help. A new key needs one line, not three.
- The screen works without zero-cp. Its information can differ from the API's when the two are out of step; the API stays the source for remote clients.
- Remove and stop need an extra step. The typed name and the Cancel default cost a key press each time.
- The 500-line cap drops older lines of a log. The full log stays in the file; the screen shows the tail only.
- The `o` picker and the remaining CLI commands must stay in step with the screen's actions. A change to one needs a change to the other.
- Not part of this: mouse support (#181 stays open), and styled help for `zero ls`.
