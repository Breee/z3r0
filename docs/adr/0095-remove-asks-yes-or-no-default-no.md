---
status: proposed
date: 2026-12-30
deciders: Breee
requirements: []
---

# 0095. Removing a workspace asks y or n, default No

## Context and Problem Statement

Removing a workspace deletes its sandbox and revokes its access. ADR 0059 and ADR 0071 made the user type the workspace name to confirm, in the screen (`r`) and at `zero rm` / `zero workspace rm`. The user asked for a plain y/N question with No as the default, both in the screen and on the command line. This changes the decision of 0059 and 0071 for removal only; stop and pause keep their questions.

## Decision Drivers

* The removal shows what only the sandbox holds before the question (unpushed work), so a short question is enough.
* The default must be the safe answer: an empty answer or Enter does nothing.
* One answer in the screen and on the command line, same words (P4, P5).

## Considered Options

* Keep the typed name (ADR 0059, 0071).
* A y/N question with default No, same in the screen and on the command line.
* Remove without any question (only `-y`).

## Decision Outcome

Chosen option: "a y/N question with default No", because it keeps the unpushed-work listing and the safe default, and it is the same answer in both places. `-y` still skips the question. In the screen only `y` removes; `n`, `esc` and Enter cancel.

### Consequences

* (+) One short question, easy to answer; the default does nothing.
* (-) The typed name protected against a wrong workspace being picked; the screen marks the workspace in the dialog title, and the list keeps the selection visible.
* (~) ADR 0059 and 0071 keep their history; their typed-name text on removal is superseded by this ADR. `docs/spec/workspaces.md` and `pocs/45-tui-detail` keep their history and are not updated.

## Confirmation

`TestRemoveDialog` (screen: only y removes, enter and n cancel, nothing runs otherwise) and the `zero workspace rm` path through `confirmRemove` (reads y or yes, anything else aborts).
