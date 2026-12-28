# Team config as a git repo: UX examples

Status: research draft. Related: issue #270 (Share and sync workspace definitions from Git).

Decided model: `~/.config/zero` is a git repo. Config changes are committed to a
branch `zero/config-<user>-<date>` and an MR is opened. A pull that conflicts with
the local change is refused.

Legend: **real** = exists in the current CLI. **PLANNED** = does not exist yet; the
command shown is the proposed exact form.

## What the user types

1. `git clone <team-config-url> ~/.config/zero` once, then `zero ls`.
2. `zero workspace new NAME DIR...` to add a workspace (real), which commits and opens an MR (PLANNED behaviour).
3. `zero -w NAME up` to run a workspace (real).
4. `zero config pull` to take reviewed changes (PLANNED); on conflict, resolve with git rebase (`git -C ~/.config/zero rebase --continue` or `--abort`; zero prints these PLANNED).
5. `zero -w NAME status` to inspect a workspace (real). Backups are ignored by git automatically (PLANNED ignore rule).

## 1. First time a new member joins (PLANNED clone flow, real `zero ls`)

```
$ git clone git@github.com:acme/zero-team-config.git ~/.config/zero
Cloning into '/home/dev/.config/zero'...
done.
$ zero ls
  WORKSPACE  STATUS  TOOL  DIRS  ACCESS  RULES
```
Clone is plain git (real). The `zero ls` header is real; rows depend on the team's workspaces.

## 2. Adding a workspace: `zero workspace new` (real command, PLANNED output)

```
$ zero workspace new api-review ~/src/api
PLANNED: committed config to branch zero/config-dev-2026-01-15 (a1b2c3d)
PLANNED: opened MR https://github.com/acme/zero-team-config/pull/12
```
The `workspace new` command exists (real). Commit, branch and MR lines are PLANNED.

## 3. Changing a policy rule: reviewer merges, member pulls (PLANNED)

```
$ zero config policy set api-review allow-egress api.github.com
PLANNED: committed config to branch zero/config-dev-2026-01-16 (d4e5f6a)
PLANNED: opened MR https://github.com/acme/zero-team-config/pull/13
# reviewer merges PR 13 on the forge, then:
$ zero config pull
PLANNED: fast-forwarded ~/.config/zero to e7f8a9b (1 change)
```

## 4. A conflicting pull: refused, resolved with rebase (PLANNED)

zero never auto-resolves and never force-pushes.

```
$ zero config pull
PLANNED: refused: local commit conflicts with origin/main in config.yaml
PLANNED: rebase in progress; to resolve:
PLANNED:   git -C ~/.config/zero status
PLANNED:   edit config.yaml, then: git -C ~/.config/zero add config.yaml
PLANNED:   git -C ~/.config/zero rebase --continue
PLANNED:   or abandon with: git -C ~/.config/zero rebase --abort
```
The user runs the git commands above (`status`, edit, `add`, `rebase --continue`, or `rebase --abort`). The `git` commands are real git; the zero refusal and its printed steps are PLANNED.

## 5. Backups excluded: `git status` (real git, ignore rule PLANNED)

```
$ git -C ~/.config/zero status --short
 M config.yaml
?? workspaces.d/api-review.yaml
$ ls ~/.config/zero
config.yaml  config.yaml.bak  workspaces.d/
$ git -C ~/.config/zero check-ignore -v config.yaml.bak
PLANNED: .gitignore:1:*.bak  config.yaml.bak
```
`config.yaml.bak` is ignored by a PLANNED `.gitignore` rule `*.bak`. The
`git status` and `ls` lines are plain git/shell output, but the ignore line is PLANNED.

## EXAMPLES (throwaway HOME, real output)

A throwaway HOME was used (`HOME=$(mktemp -d)`). `zero ls` printed the real header.
Its leftover lines came from shared system state `/var/lib/zero/input`, not from
the throwaway HOME. `zero workspace new demo` was run in the same HOME, and its
output was not separated from that leftover text. No `git status` was captured
because the throwaway HOME is not a git repo yet.
