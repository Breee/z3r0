# long-running-session

Use when the owner asks for work that runs across many agents or hours.

## Rules

- Durable state lives in the issues and the project board, never in chat. Start a session by reading the board (`make board-check`) and the open issues.
- Keep one ordered queue. Features come before reviews, docs and board upkeep.
- VMs only through KubeVirt (`scripts/dev-vm`), never hand-made QEMU; at most ONE VM running across all agents.
- Never end a turn with a question while unblocked work exists. Pick the next item and continue.
- A question that `AGENTS.md` allows goes into the owner's questions file, with examples, and never halts unrelated work.
- An agent that stops on a question only pauses the part that depends on the answer.
- Refill the queue on every report, before waiting for the next one.
- Brief every subagent with: goal, DONE criteria, push early (after each commit), timeouts (a command over 10 min is split or aborted), and when to stop and report.
- Stop waiting for an agent that has not reported after its timeout: check its branch and PR on GitHub, then reassign or mark blocked.
- Verify every agent claim against GitHub (commit on origin, CI status, PR state) before recording it as done.
- Reviewer findings are not passed on unchecked: each finding is fixed, answered or rejected in the PR.
- Set `TMPDIR`, `GOTMPDIR` and `GOCACHE` under `/dev/shm`, never `/tmp`.
- Clone from `origin` on GitHub, never from a local checkout that may be stale.
- Report status to the owner from the board and GitHub, not from memory; say plainly what is blocked and why.
- Wake-up and hung-agent detection are not available in opencode as checked here; do not rely on timers. Poll the board on each turn instead.
