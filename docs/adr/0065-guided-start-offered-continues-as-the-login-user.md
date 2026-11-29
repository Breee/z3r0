---
status: accepted
date: 2026-11-29
deciders: bree
requirements: [Z-INV-1]
---

# 0065 — A guided start, offered; after setup the screen goes on as the login user

## Context

A walk-through as a newcomer (#193) found 45 unclear spots and five steps nothing tells a new person: sign in to GitLab, sign in for models, start in a Git repository, recreate the sandbox after a change, review the agent's branch. Setup ends with "then type: zero".

The user, 2026-11-29: "why can we not continue in the tui after setup? i definitely want a guided start", "work out the best UX possbible. but ASK if someone wants the tutorial", "also \"zero tutorial\" should always run it again.", "it must make 100% sense to someone that has no clue", "tui header should show the status of our components too.", "if we are in the TUI, all progress is shown there / but it should be runnable without tui as well of course, with cli params."

## Decision

1. zero has a guided start (spec `docs/spec/cli.md`, section 5): what zero is, checks with their fixes, first workspace, what the agent may do, start, next.
2. It is offered with yes, no, not now. No is remembered per login and never asked again. `zero tutorial` always runs it.
3. It is offered when setup ends on a terminal and at the first `zero` without a command of a login that has not answered.
4. Setup runs as root; the guided start runs as the login user. Setup starts it with `sudo -u LOGIN zero tutorial`. zero's screen never runs as root beyond the setup question and its steps.
5. The workspace screen's top block shows the state of zero's parts. Sign-in checks run in the background and are kept for a minute.
6. A start begun from the screen shows its steps inside the screen.
7. zero's screens, messages and help use plain words: container tool, sandbox service, GitLab sign-in, access, rules, AI model service. Config keys, flags and file names keep their names.
8. Everything runs without the screen by commands and flags, with plain lines. Without a terminal zero asks nothing.

## Consequences

- One more command (`tutorial`) and one state file per login.
- Texts in tests change with the words.
- The guide and the screens say the same; the guide is no longer needed for the first start.
- Not decided here: sign-in from inside the screen (zero shows the command; the person runs it).
