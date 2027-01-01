---
name: feature-development
description: Use when starting, building, reviewing or closing any change to zero. The end-to-end flow from issue to merged PR with proof; links the rules in AGENTS.md and DEVELOPMENT.md instead of repeating them.
---

# Feature development

Rules: `AGENTS.md` (hard rules, merges, commits). Steps: `DEVELOPMENT.md` section 6 and 7. Tracking: skill `project-management`. Design: skill `architecture`.

## Flow

1. **Issue.** GOOD and DONE in the body, one `type:` label, Phase set (unsure → `Track`). No issue, no work.
2. **Research.** Read the tool's docs and prior art (skill `architecture`). Sources in the issue body.
3. **PoC.** `pocs/NN-name/` with README and `run.sh`, before code relies on a claim.
   - `run.sh` asserts every README claim and exits non-zero on any failure.
4. **Smallest change.** One path. Tests that fail without the change. Docs from `DEVELOPMENT.md` section 8.
5. **Test.** `make test`; the live check from `DEVELOPMENT.md` 4.3 in a disposable VM (`scripts/dev-vm`).
6. **Push.** Every commit to `origin main` at once: `<what> (#N)`.
   - After every push to main, check CI. No branch protection exists; a broken push stays broken.
   - Quote YAML front matter values that contain a colon (`description: "a: b"`); an unquoted colon broke the docs build.
7. **Independent review.** Give the review to a subagent with a shell. A reviewer without a shell cannot run tests and does not count. Brief: issue GOOD/DONE, diff, proof commands. Findings go on the PR.
8. **Live proof.** Run the real command on the real path, quote up to 5 decisive lines, cuts marked ….
9. **Merge and close** per `AGENTS.md` (local squash merge as the owner, push, PROOF + REVIEW in one closing comment).

## Discipline

- Stay on the goal in the issue. Note side findings in the issue body or a new issue; do not fix them in this PR.
- No rabbit holes: after a time box with no progress, stop and write the block into the issue body.
- Report only verified facts. Label anything else `read` or `unverified`. Never write "works" without a quoted run.
- Do not use "Closes #N" in a PR to close an issue; close it after the proof exists.
- Do not add comments to issues beyond the one closing comment (`AGENTS.md` rule 4).
- Use `/dev/shm` for scratch and clones. `/tmp` is small and fills up.
- Answer the owner short and plain: what is done, what is proven, what is open.
- Verify a reviewer's suggestion against existing commands before passing it on. Dropping `--endpoint` created a second sign-in discovery path.
