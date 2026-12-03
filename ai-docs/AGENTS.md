# ai-docs — Agent Rules

Planning + tracking for Z3R0. Source docs: `../docs/architecture/summary.md`, `../docs/architecture/` (requirements: `requirements.yaml`), decisions: `../docs/adr/`.

## Layout

```
ai-docs/
├── AGENTS.md                 # this file
├── decisions.md              # moved → ../docs/adr/ (MADR)
├── caveats.md                # known gaps, risks, gotchas
├── attack-paths.md           # moved → ../docs/attack-paths.md
└── sprints/NN-<slug>/
    ├── README.md             # sprint goal, feature list, status table
    └── FNN-<slug>/
        ├── feature.md        # plan, DONE/GOOD, status, log
        └── review.md         # copy-paste commands for the user to verify
```

## Rules

- HARD RULE: never hack around bugs, design flaws or security-relevant limits. Record caveat + bug report in `upstream/`, ask the user. See `../AGENTS.md`.

- Work in sprints. One sprint = one directory. One feature = one directory.
- Keep everything short. No fluff. Bullets over prose.
- Update feature `Status` + `Log` on every meaningful change.
- New decision → new `../docs/adr/NNNN-<slug>.md` (MADR, front matter `requirements:` IDs). New gap/risk → append to `caveats.md`; new unblocked attack path → `../docs/attack-paths.md` (next P-number, row in index + area).
- Feature is DONE only when every `Proof` step passed and its result is logged.
- Do not rebuild OpenShell/GitLab/K8s. Evaluate and compose.
- Work step by step: one Plan step at a time, then stop for user review.
- Replayable: every step appends to `review.md` the exact commands (copy-pasteable, in order) + expected output. `feature.md` Log gets a 1-line summary. Reusable commands go into `scripts/`.
- One commit per step; message `FNN step N: <what>`.

## Feature template

```
# FNN — <title>
Status: todo | doing | blocked | done
Description: <1–2 lines, what + why>
Goal: <1 line, outcome>
Plan:
1. <step>
DONE: <checklist of objective completion criteria>
GOOD: <quality bar beyond DONE>
Proof: <commands/tests that show it works + expected result>
Log:
- YYYY-MM-DD: <what happened>
```

## Status values

`todo` → `doing` → `done`; `blocked` needs a reason in Log.

## review.md template

```
# FNN — Review
## Step N: <title>
<command block>
Expected: <output / exit code>
```
