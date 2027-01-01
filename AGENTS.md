# zero — Agent Rules

These rules are for coding agents and for people. Developing zero without an agent: [DEVELOPMENT.md](DEVELOPMENT.md) (architecture, layout, build and test, principles P1–P5 and code rules G1–G10, issue and proof flow, PR checklist).

## Commit identity and merges

Commits: author and committer are the repository owner (the git config of the machine's owner, Julian Wachter <julian@corewire.de>). No other names, no Co-authored-by or Signed-off-by lines. This also applies to branches, squash merges (check the message before merging) and subagents. Never merge through the REST API or the web UI: merge locally with git (a squash commit made as the owner, message ending "(#PR)"), push it, then close the PR if GitHub does not mark it merged.

## Principles

People use zero every day. Every change is checked against these (details: `DEVELOPMENT.md` section 5, P1–P5):

- **P1 Standards and best practice** — follow the established convention of the platform and the tool (FHS, XDG, systemd, the tool's own docs) before inventing one.
- **P2 Modular** — one job per package and function; one way to do a thing; a second way needs an ADR.
- **P3 Secure by design** — least privilege; only root decides what root runs; fail closed.
- **P4 Easy to use** — the default needs no configuration; every error says the command that fixes it (G7).
- **P5 Simple to understand** — a user can tell from `zero doctor` and one page what zero does and why; one concept per word.

## Quick rules for changing code

- Read `DEVELOPMENT.md` sections 2 (architecture) and 5 (principles and code rules) before editing `internal/`.
- Adding a service (Jira, Grafana, Argo CD, a model provider, …): use the skill `.opencode/skills/add-integration/SKILL.md`; the model is in `docs/architecture/credentials-and-login.md`.
- Build and test: `make test`; live checks per `DEVELOPMENT.md` section 4.3, output quoted in the issue.
- **Prefer a disposable VM for development, installation and risky tests.** Do not mutate the host for a test that a VM can run. Use KubeVirt through `scripts/dev-vm` (guide: `docs/development-vm.md`); it creates an Ubuntu VM, copies the working tree over SSH, and deletes its disks and key on cleanup. VM tooling belongs to the stack repository, not zero's runtime or installer.
- **Local test services** (the stack repository runs them on the owner's machine; use before any external system such as gitlab.com or a real account): `gitlab.localhost` (GitLab), `litellm.localhost` (LiteLLM), `spire.localhost` (SPIRE server, Traefik TLS passthrough by SNI; SPIRE terminates its own TLS). Check that one answers first (`curl -sS -o /dev/null -w '%{http_code}\n' https://<host>/`). From a VM, forward loopback 443 to Traefik, add `gitlab.localhost` and `litellm.localhost` to `/etc/hosts` (`scripts/phase1-check.sh` does this; it does not add `spire.localhost`), and trust the stack mkcert CA as `scripts/phase1-check.sh` does (`GLAB_HOST=gitlab.localhost`). Fixtures are throwaway: delete them after the test. Never print or commit root tokens or master keys, and never copy them into a VM or sandbox. At most one KubeVirt VM at a time.
- A PR that changes user-visible behaviour updates its EXAMPLES section with up to 5 decisive lines of real output, cuts marked … of the new behaviour (CONTRIBUTING.md, PR rule 1).
- Every change has an issue with GOOD and DONE; commits `<what> (#N)`; **always push every commit to `origin main` immediately**, including work awaiting review. Pushing does not close an issue or replace PROOF/REVIEW.
- Name the gateway on every `openshell` call (G1, target of #205); `openshell` only from `internal/sandbox/openshell`, `glab` only from `internal/forge/gitlab` (G2; known exceptions listed there); no secret value in a file, log or the sandbox (G5); refuse on error (G6).
- Feature work follows skill `.opencode/skills/feature-development/SKILL.md`; designs of outside tools follow `.opencode/skills/architecture/SKILL.md`.
- After each merged change and each owner correction, the orchestrating agent runs subagent `workflow-improver` (`.opencode/agents/workflow-improver.md`) on the lesson and reviews its PR. It never merges its own PR.
- New user-visible behaviour or a new component: subagents `researcher` → `architect` → council (`council-simplicity`, `council-user`, `council-security`; 2 of 3 approve, security has veto; all read-only, `.opencode/agents/`). Decide from best practice, a pattern already decided in this repo, or an established cloud-native tool, and record the source; this includes what the user types, configures or notices. Ask the owner only when none of these answers it, or for a security trade-off: write every question into a file, with examples the owner can understand and answer. Write "approved" only with the owner's words quoted. Bug fixes and small changes skip this. Builder, reviewer and tester are the existing `general` and `review` agents. No merge without review by an agent that did not write the change; check for conflict markers first.
- Finding code: if `.codegraph/` exists (run `codegraph init` once; it stays out of git via `.git/info/exclude`), use CodeGraph (`codegraph_codegraph_explore`, or `codegraph explore "<symbols or question>"` in the shell) before grep or reading files. Make small, targeted edits rather than whole-file rewrites; give cheap tasks (docs, test updates, reviews) to subagents with short briefs; run only the package tests you need until the final `make test`.
- A decision changes → ADR in `docs/adr/` first. Docs that change with the code: `DEVELOPMENT.md` section 8.
- **Until zero's first release there is no compatibility promise.** Breaking changes are allowed and rebuilds are free: no `/v2`, aliases, shims or migration code. A breaking change updates the spec, clients and tests in the same PR. Remove this rule at the first release.

## HARD RULE: output length

Hard maxima, headings and code included: reply to owner 8 lines; subagent brief 10; subagent final report 10; issue body 25; PR description 30; issue/PR comment 10; README or doc change 40 added lines. Command output: at most 5 decisive lines, cuts marked …. No preamble, recap, or restating the brief or diff. Over the limit: cut. Put these limits in every brief.

## HARD RULE: never expose real URLs or internals

Everything zero publishes is public: issues, comments, commits, code, tests, fixtures, docs, PoCs, caveats, upstream reports. None of it may name a user's or an employer's systems.

1. Never write a real host name, URL, user name, user or project id, repository or group path, token name, team or product name, or anything else internal to a person's or company's environment. The only exceptions are zero's own repository, public projects zero depends on (OpenShell, uniget, GitLab, …) and zero's public test group on gitlab.com, `corewire/technology-and-research` (its projects `developer`, `developer2`, …).
2. Use placeholders instead: `gitlab.example.com`, `a self-managed GitLab instance`, `<host>`, `alice`, `1001`, `group/project`. Test fixtures use made-up values, never values copied from a real system.
3. Check before you publish: read the text for any of the above (also in command output you paste as PROOF). When in doubt, leave it out or ask the user.
4. If something leaked: remove it at once. Delete the issue or comment and recreate it; an edit is not enough, because GitHub keeps the edit history. Tell the user what was exposed and where, and what only they can remove (e.g. a revision in an issue's edit history).

## HARD RULE: never hack around limitations

If you hit a limitation that may be a bug, a design flaw, or something that would break a security invariant — in OpenShell, podman/docker, glab, gh, opencode, GitLab, or anything else:

1. Stop. Do not work around it (no relaxed policy flags, path tricks, disabled checks, retries that hide the error).
2. Write it down: `ai-docs/caveats.md` entry (C-number) with the exact symptom and versions.
3. Look upstream, in this order, and write the result into the caveat:
   1. Is there a newer version that fixes it? Read its release notes and try it (PoC, no sudo needed for a throwaway gateway).
   2. Else: is there an open issue or pull request that fixes it? Link it.
   3. Else: write a submittable bug report: `ai-docs/upstream/<project>-<slug>.md` (upstream issue template, repro, expected vs actual, versions). It gets reported.
4. Tell the user and let them decide. A documented, intended config option may only be used if the user approves it as a decision (new ADR in `docs/adr/`).

## HARD RULE: research and PoC before building

Instead of hacking you MUST research and you MUST do a PoC.

1. Research first: read the docs of the tool (and its own help output) before you build on it or say what it can or cannot do. Sources go into the issue.
2. PoC second: show it works in `pocs/NN-name/` (run script, README with result) before it goes into zero's code.
3. Only then build it into zero, from what the PoC showed.

## HARD RULE: project management

GitHub issues + GitHub Project **zero** (https://github.com/users/Breee/projects/2) are the source of truth and must be up to date at all times. Milestones are not used. Load skill `project-management` before creating, starting, or closing work.

1. Every work item has an issue before work starts: one `type:` label (feature, enhancement, bug, security, caveat, upstream; templates in `.github/ISSUE_TEMPLATE/`), added to the project with Phase (+ Severity for bug/security/caveat). No untracked work.
2. Every issue states **GOOD** (the target behaviour/quality bar) and **DONE** (checkable exit criteria) in its body.
3. Commits reference the issue: `<what> (#N)`. Always push every commit to `origin main` immediately, including work awaiting review.
4. The description is the issue: new facts, decisions, status and block reasons go into the body, by editing it. An agent posts at most one comment per issue, the closing one, with PROOF and REVIEW together (length: see output length rule). No progress, status, research or agent-report comments; work in progress and review findings go on the PR. Exception: answering another person. Anyone delegating to a subagent passes this rule on.
5. Closing requires **PROOF** (commit(s), exact commands run, decisive output showing each DONE criterion met) and **REVIEW** (a subagent checks the result against GOOD/DONE before closing; findings and their resolution), both in the closing comment of rule 4.
6. Status changes (blocked, postponed, moved, not planned) are reflected immediately: project Status/Phase, `status:blocked` label, and the reason in the body.
7. Every new issue gets a Phase on creation (see `ai-docs/phases.md`). Unsure → `Track`.
8. Closing an issue or merging a PR sets project Status = Done. The Sprint field is not used.
9. Status reports start with `make board-check` and only cover the current phase.
10. When a phase exits, its leftovers move to the next phase in the same change.

More rules: `ai-docs/AGENTS.md`. User guide (Hugo site): `docs/AGENTS.md`.
