# PoC 38: a start inside the workspace screen

Issue #194.

## Question

Can a start begun from the workspace screen show its steps inside that screen, while the child runs without a terminal? Can the plain lines zero writes on stderr drive a pure, testable bubbletea model? What happens when policy widening needs a question the child cannot ask?

## Result (2026-11-29, bubbletea v2.2.0, lipgloss v2.1.1)

Yes, with a stand-in child. The screen keeps the alt screen and shows the steps. The child gets its own session and no terminal. `run.sh`: 40 PASS, `fails: 0`.

| Check | Result |
|---|---|
| Frame titled `start(NAME)` with one line per step | yes |
| Running step shows a spinner and seconds, done step a green check and the reported time | yes |
| Failed step shows a red cross, the last 8 output lines wrapped, `enter back` | yes |
| Success shows `ready` and `enter back` | yes |
| Widen refusal shows the widening lines and `press a to see and approve them in the terminal` | yes |
| Pressing `a` prints `would run: zero -c NAME up (in the terminal)` after exit | yes |
| ctrl+c returns from the screen and signals the child's group: SIGTERM, then SIGKILL after 2 s | code path present |
| Every line fits 80x24 and 50x18 | yes |
| Frames print without a terminal through `frame W H SCRIPT` | yes |
| Real zero start, real approval in a terminal | not tested |

## Findings

- Without a terminal, `step` in `internal/zero/progress.go` writes plain lines: `NAME ...`, `NAME: done (T)` and `NAME: failed (T)`. A `lineWriter` hands them to the model one line at a time. All other lines are kept as a tail; the tail is wrapped, not cut.
- The model is pure. It holds the steps, the output tail and the ending. It never starts or signals a process. The parent owns the child and sends line and exit messages into the program.
- The child has pipes for stdout and stderr and a pipe with its write end closed for stdin. `Setsid` gives it a process group. The screen swallows ctrl+c, so the parent signals the group, not the child: SIGTERM first, SIGKILL after 2 s.
- A refusal is just another plain line: it contains `policy widening not approved`. The screen shows the widening lines and the hint. The `a` key leaves the screen; the caller then runs the approval command with the terminal attached.
- The frame keeps the last step and the ending in view when the body is shorter than the output. The box and its footer stay inside the window at 80x24 and 50x18.

## Sources

- bubbletea v2 `ExecProcess` docs: `charm.land/bubbletea/v2/exec.go` (`ExecProcess` pauses the Program and resumes it after the command exits).
- bubbletea examples: `examples/realtime` and `examples/send-msg` in `github.com/charmbracelet/bubbletea/tree/main/examples` (messages sent into a running Program, view driven by model state).
- `internal/install/progress.go`: `lineWriter`, pure `progressModel`, child in its own session, SIGTERM then SIGKILL on ctrl+c.
- `internal/zero/progress.go`: the `step` plain-line format without a terminal.
- `pocs/32-k9s-style-tui`: `frame` subcommand, `ptyrun.py`, frame helpers in `run.sh`.
- `pocs/34-gvisor-runtime/README.md`: form of this report.

## Limits

- The child is a stand-in (`child.sh`), not zero. The lines and timings are made up.
- Approval in the terminal is not run. `a` only prints the command that would run.
- The ctrl+c signal path is implemented but not driven through a pseudo terminal in `run.sh`; the pty checks cover ok, fail and widen.
- No claim about a real gateway, sandbox, policy server or container tool.

## Run

    pocs/38-in-screen-start/run.sh

Builds `poc38` in a temporary directory, checks frames at 80x24 and 50x18, then drives the screen through PoC 32's `ptyrun.py` with the stand-in child. `fails: 0` means the result above was seen again. To look at one frame:

    cd pocs/38-in-screen-start && go run . frame 80 24 ok-midway

The scripts are `ok-midway`, `ok`, `fail` and `widen`.
