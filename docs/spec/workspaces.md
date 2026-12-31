# Spec: workspaces and contexts

Status: draft (#71). Built: config, context resolution, `zero workspace`, `-w` (ADR 0083, replaces `-c`/`ZERO_CONTEXT`), migration (#75); multi-directory sandbox with repo directories, workspace policy block (ADR 0082, replaces the union of repo policies), one token for all projects (#76). input directories (#77, ADR 0039); `zero ps`, unpushed check and typed name on `rm` (#79); bash completion (#80); `tools` per workspace (#132).

## 1. Concepts

| Term | Meaning |
|---|---|
| Workspace | One sandbox. Named. Holds 1..n directories. Like a VS Code multi-root workspace. |
| Directory | A host directory in a workspace. Kind `repo` (git) or `input` (no git repo). |
| Context | The workspace a command acts on. kubectl-style. |
| Directory choice | Workspace remembered for the repository, set by the `w` key on the workspace screen. |

Rules that do not change: agent never sees real secrets; the only exit for work is `git push` (ADR 0027); policy is read from the host, never from the sandbox.

## 2. Files

`~/.config/zero/config.yaml` (written by zero, user may read/edit):

```yaml
workspaces:
  team:
    sandbox_backend: docker-rootless
    directories:
      - ~/src/api
      - ~/src/web
      - ~/notes/specs
  developer:
    directories:
      - /tmp/opencode/developer
```

Runtime state stays per workspace: `~/.local/state/zero/<ID>/` (port, forge token id, policy sha, lock, `runtime`, `gateway`). Sandbox name `<ID>`. The ID is `z-` and 12 hex digits, made once and recorded in the name-to-ID mapping `~/.local/state/zero/workspaces.yaml` before anything else; every workspace has a `z-` ID; there is no pre-ID form (ADR 0077, amended). The user's output shows the workspace name, not the ID.

`runtime` (ADR 0061) is written when the sandbox is created. A flag at the first `zero up`, then `sandbox_backend:` in the config (ADR 0061, amended), then podman when installed, else the first installed runtime decides it. An existing sandbox keeps its runtime until `zero rm`. Each runtime has its own gateway, named in the `gateway` state file; state without `runtime` or `gateway` files uses the configured gateway, or `openshell` when none is configured. With no `/var/lib/zero/runtimes` file nothing is set up and `zero up` asks for `sudo zero install`. `zero ps` shows the tool in the `TOOL` column.

`tools` (optional, built in #132, ADR 0043) lists the GitLab MCP tools of a workspace:

```yaml
  team:
    directories: [...]
    tools: [default]                      # the default list (15 read tools)
  small:
    directories: [...]
    tools: [get_project, list_branches]   # own list; names can stand next to default
```

Without `tools` nothing changes for the workspace. A name without an entry in zero's tool table (`gitlab.Tools` in `internal/forge/gitlab/gitlab.go`) fails when the config is read. The token gets the permissions of the policy capabilities plus those of the listed tools; a changed list re-mints the token at the next `zero up`. `zero -w NAME workspace inspect` shows the list the token was minted for. A wrong name stops every zero command until the file is fixed, like a wrong workspace name. Changing the order of the list also re-mints. The setting is edited in the file, there is no command for it. Limit: the sandbox cannot reach the MCP endpoint (ADR 0046), so until the MCP gateway is built into zero the list decides the token's permissions only.

`instructions` and `skills` (optional, built in #161, ADR 0049) list files and directories with a `SKILL.md`:

```yaml
  team:
    directories: [...]
    instructions: [~/zero/instructions/review.md]
    skills: [~/zero/skills/go-review]
```

`zero up` copies them next to the input directories (`/tmp/zero-input/.zero/instructions/<file>`, `/tmp/zero-input/.zero/skills/<name>/`, read-only mount, same size limit, same conditions: input root from `zero install`, not with the `vm` backend) and writes the sandbox's opencode user config (`~/.config/opencode/opencode.json`, fields `instructions` and `skills`). zero records the checksum of what it wrote; a file there that zero did not write is left alone with a note. A skill may also be a folder below `~/.local/state/zero/skills` (the LiteLLM pull, ADR 0105) without being in `directories:` (ADR 0049, amended for #565); nothing else under the state folder is allowed. A missing path, a skill directory without `SKILL.md` or two entries with the same base name fail when the config is read. Removed entries are removed from the sandbox at the next `zero up`. Limit: only opencode is told.

Names: free text chosen by the user, unique, at most 100 characters, no control characters, no space at either end, not starting with `-` (ADR 0077). `zero -w OLD workspace rename NEW` keeps the ID. It also recovers a rename made by hand: OLD is the mapped name zero still knows and NEW is the new name in the config. Directory paths stored as resolved absolute paths (symlinks resolved).

## 3. Which workspace a command acts on

`-w NAME` names it and never asks (ADR 0083). Without `-w`:

1. a directory that belongs to workspaces (the git repo around cwd, or cwd) asks at a terminal, listing the matching workspaces; the answer is used for this command only and nothing is remembered
2. without a terminal, or outside any workspace directory: the command stops and names `-w NAME` (zero workspace ls lists them)

There is no current workspace, no `ZERO_CONTEXT`, and no remembered choice per directory (ADR 0080 is superseded).

Exception (built in #75): `zero up` inside a git repo that belongs to no workspace creates a new workspace for that repo, only when it runs at a terminal or with `-w NAME`.

Every command that acts on a workspace prints its first line to stderr:
`workspace: team` names the workspace the command acts on.


## 4. Commands

```
zero workspace                         list the workspaces and their directories
zero completion bash             bash completion, completes workspace names for -w
zero -w NAME workspace create [PATH...]  create (default PATH = cwd). No sandbox yet.
zero -w NAME workspace add [PATH...]    add directories to the workspace (default cwd)
zero -w NAME workspace drop [PATH...] remove directories from the workspace
zero -w NAME workspace rm        = zero rm + delete config entry

zero -w NAME up | web | code | status | down | logs | rm    act on the named workspace (or the one asked for)
zero ps                          all workspaces + live status + orphans
```

`ls` output:

```
  WORKSPACE  STATUS   TOOL    DIRS  ACCESS      RULES
* team       running  podman  3     gitlab 20h  ok
  developer  paused   docker  1     gitlab 6h   changed
leftover: access 29481100 zero-old@io/0123456789abcdef/5e1f… (recorded nowhere on this machine; zero does not touch it, it expires on 2026-12-18)
```

Built in #79, columns and leftover lines changed in #145. TOOL is the container tool the sandbox uses, empty for a MicroVM sandbox and for a workspace with no sandbox yet and no `sandbox_backend:` in its config (#180). STATUS is `running`, `paused`, `none` or `unknown` (a state dir exists but its sandbox service cannot list sandboxes). ACCESS is the GitLab sign-in and the time left (`none`: no access; `no answer`: GitLab did not answer). RULES is `ok`, or `changed` when the rules in the directories differ from the ones the sandbox runs with (the next `zero up` applies them), `-` when no rules are recorded. One `leftover:` line per thing without a workspace, with the command that removes it (`zero workspace rm NAME` accepts the old mapped name or the `z-*`/`zero-*` ID): an access with this machine's name that zero recorded nowhere here (left to expire, ADR 0076), `stopped mint` (the next `zero up` revokes it), or `no workspace` when its sandbox is still there, a `z-*` or `zero-*` sandbox, a state directory or an input copy. `zero ps` only lists; `zero-cp` revokes access it recorded whose sandbox is gone. With a glab login that has administrator rights, `zero ps` also prints a `warning:` line recommending Admin Mode (ADR 0076). A multi-line legend goes to stderr, one line per column.

## 5. Examples

### 5.1 First use, single repo (today's flow, unchanged)

```
$ cd ~/src/api
$ zero up
workspace: api (new)
zero-api ready: http://127.0.0.1:31234 dir /tmp/zero/api
```

No workspace matched → workspace `api` created from cwd. Same as today.

### 5.2 Multi-repo workspace

```
$ zero -w team workspace create ~/src/api ~/src/web
$ zero up
workspace: team (cwd)
zero-team ready: http://127.0.0.1:31240 dir /tmp/zero/api /tmp/zero/web
$ zero -w team workspace inspect
...
gitlab access: group/api, group/web; rules: git.read, git.commit, git.push, ...
```

Sandbox layout: `/tmp/zero/api`, `/tmp/zero/web`. One GitLab access with `project_ids: [api, web]`. The policy is the workspace's `policy:` block in zero's config (ADR 0082). A repo directory's `.zero/policy.yaml` is not read; `zero up` refuses to start while one is present. `zero ps` shows the policy's hash.

### 5.3 Add an input directory

```
$ zero -w team workspace add ~/notes/specs
$ zero up
workspace: team (cwd)
input specs: 14 files, 220 KiB, read-only
  excluded: .env (secret pattern)
zero-team ready: http://127.0.0.1:31240 dir /tmp/zero/api /tmp/zero/web /tmp/zero-input/specs
```

zero copies the directory, filtered, to `/var/lib/zero/input/<ID>/specs` on the host (ID is the sandbox name, the file is named after the directory's base name). The sandbox sees it at `/tmp/zero-input/specs` through a read-only bind mount (ADR 0039). Refreshed on every `up`; a directory added later needs no new sandbox. Agent edits impossible → nothing to lose. A sandbox created before #77 has no mount: `zero rm && zero up` once. Podman gateway only.

### 5.4 Add a repo to a running workspace (widening)

```
$ zero -w team workspace add ~/src/infra
$ zero up
workspace: team (cwd)
policy widens for zero-team:
  + network registry.terraform.io
  + capability gitlab.pipeline.read
approve? [y/N] y
gitlab access: rotated (api, web, infra)
```

Live: clone, new token (#70 rotate flow), egress added. The prompt lists the new hosts and capabilities the workspace policy gains; the added project itself is not asked for again, `zero workspace add` is the user's decision. Non-interactive (`up` from script) refuses widening unless `--approve`.

### 5.5 Remove a repo (narrowing)

```
$ zero -w team workspace drop ~/src/infra
$ zero up
workspace: team (cwd)
gitlab access: rotated (api, web)
/tmp/zero/infra: unpushed: feat/x (1 commits) -> kept in sandbox, not reachable via access
```

Token narrowing is immediate; the push gate refuses the removed repo at once. Egress narrowing is immediate too: `zero up` replaces the forge rule (#52) and the rule for `network.allow` (#141). Built in #76: the checkout of a removed directory stays in the sandbox; the unpushed line is printed if the sandbox is running (#79). All repo directories of a workspace must be on the same forge host.

### 5.6 -w names the workspace

```
$ zero -w developer workspace inspect
workspace: developer
```

### 5.7 Destructive command

```
$ cd ~
$ zero rm
workspace: team (cwd)
unpushed: api: feat/login (2 commits), uncommitted changes (1 files); web: none
type workspace name to delete: team
removed zero-team
```

`-y` skips the prompt but still prints the unpushed line. Built in #79, also for `zero -w NAME workspace rm [-y]`. Unpushed = branches with commits that are on no remote branch of the checkout (as of its last fetch or push; commits of the host checkout count as safe), and uncommitted files. A paused or unreachable sandbox shows `unknown`. Any other answer than the name ends the command without a change.

A sandbox created again starts from the host checkout. Its merge request branches `zero/<topic>` stay on the forge, and the workspace keeps updating the ones it created (ADR 0085, ownership on the host by workspace ID); a new sandbox of the same workspace continues them with `git pull`. The gate allows no delete. Built in #115; ownership in #230.

### 5.8 Ambiguous cwd

```
$ zero -w hotfix workspace create ~/src/api
zero: ~/src/api is in workspaces team, hotfix; name one with -w NAME (zero workspace ls lists them)
```

### 5.9 Two branches of one repo in parallel

Use git worktrees on the host: `~/src/api` and `~/src/api-hotfix` are different paths → different workspaces, no ambiguity. Each workspace clones the branch checked out in its directory.

### 5.10 Directory moved or deleted on host

```
$ zero up
workspace: team (cwd)
zero: directory ~/src/web missing; zero -w NAME workspace drop it or restore it
```

No silent drop.

### 5.11 Migration from today's state

Existing `~/.local/state/zero/zero-<repo>/` without config entry: the first command run inside that repo registers it as workspace `<repo>` with the repo as directory (state does not record the host path, so it cannot be registered from elsewhere). No sandbox recreate. Verified #75.

## 6. Directory handling

| | repo | input |
|---|---|---|
| Detect | directory has `.git` (without a forge remote: checkout, no token, no push) | no `.git` |
| Into sandbox | git bundle of host branches, tags and HEAD (no stash, #116), current branch checked out | filtered host copy, read-only bind mount at `/tmp/zero-input/<name>` |
| Uncommitted host changes | not included (warn) | included |
| Excluded | gitignored by nature | always (not overridable): the secret patterns of 6.1, symlinks, special files; plus `.zeroignore` (one pattern per line: file name or path relative to the directory, shell wildcards) |
| Exit | `git push` via forge token | none |
| Policy source | none: input directories carry no policy (the workspace's `policy:` block applies) | none (no network grants) |
| Size limit | — | 100 MiB for all input directories together, override `zero up --max-input <MiB>` |

### 6.1 Secret patterns (#72)

Never copied from an input directory. Matched on the base name, any case, at any depth. `.zeroignore` can add patterns, it cannot allow one of these.

| What | Patterns | Source |
|---|---|---|
| Environment files | `.env*`, `*.env` | gitrob `^\.?env$`; github/gitignore (Node, Python: `.env`, `.env.*`, `.envrc`) |
| Private keys, key stores | `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.jks`, `*.keystore`, `*.ppk`, `*.kdbx`, `*.asc`, `*.ovpn` | gitleaks rule `pkcs12-file` (`.p12`, `.pfx`); gitrob extensions `pem`, `key`, `pkcs12`, `pfx`, `p12`, `asc`, `ovpn`, `jks`, `kdbx`, `keystore`; `.ppk` = PuTTY private key |
| SSH keys | `id_*`, `*_rsa`, `*_dsa`, `*_ecdsa`, `*_ed25519`, `.ssh/` | gitrob `^.*_rsa$`, `^.*_dsa$`, `^.*_ed25519$`, `^.*_ecdsa$`, `\.?ssh/config$` |
| Tool credentials | `.git-credentials`, `.netrc`, `_netrc`, `.npmrc`, `.pypirc`, `.pgpass`, `.htpasswd`, `.dockercfg`, `.s3cfg`, `.docker/`, `.gnupg/` | gitrob (`git-credentials`, `netrc`, `npmrc`, `pgpass`, `htpasswd`, `dockercfg`, `s3cfg`); `.pypirc` holds the PyPI token; `.docker/config.json` holds registry logins |
| Cloud and cluster | `.aws/`, `.azure/`, `.kube/`, `kubeconfig`, `*.kubeconfig` | gitrob `\.?aws/credentials$`; kubeconfig holds client keys and tokens |
| Terraform | `*.tfstate`, `*.tfstate.*`, `*.tfvars`, `*.tfvars.json`, `.terraformrc`, `terraform.rc`, `.terraform/` | github/gitignore Terraform.gitignore ("likely to contain sensitive data") |
| Shell and database history | `.*_history` | gitrob `^\.?(bash_|zsh_|sh_|z)?history$`, `mysql_history`, `psql_history` |
| Nested git data | `.git/` | `.git/config` can hold tokens in remote URLs |

Decisions:

- **Names only, no content scan.** trufflehog and GitHub secret scanning match content (token formats), gitleaks mostly content; none of them offers a name list beyond the above. zero does not scan content: a scan of its own would cover a few formats and suggest more safety than it gives, a full scan means running gitleaks as a dependency on every `zero up`. Left out names stay a known path (P34 in `docs/attack-paths.md`): `secrets.yaml`, `credentials.json`, a key inside a `.txt`. The summary on `zero up` and `.zeroignore` are the user's means.
- **Not on the list on purpose**: `credentials*`, `*password*`, `*secret*`, `config.*`, `*.sql`, `*.sqlite`, `*.log` (gitrob has them) — too many harmless files in spec directories.
- **Repo directories are not filtered.** They reach the sandbox as a git bundle of branches, tags and HEAD: only committed content, so untracked and gitignored files (`.env`) stay on the host, stashes too (#116). A secret committed on a pushed branch is already on the forge, where the sandbox token can read it; one committed on a local branch reaches the sandbox.

## 7. Policy and credentials

- Workspace policy = the workspace's `policy:` block (ADR 0082). There is no union of repo directories' policies; a repo's `.zero/policy.yaml` is refused.
- Token permissions are per workspace, not per project (GitLab granular token: one permission set, many project_ids) → the one workspace policy applies to all repos. Recorded in `zero ps` and `zero -w NAME workspace inspect`.
- Widening vs last approved (stored `state/<name>/policy.approved`) → prompt. Narrowing → no prompt.
- One token per forge per workspace. Name `<ID>@<hostname>/<machine id>/<nonce>` (ADR 0076, 0077).

## 8. Flaws found while writing examples

| # | Flaw | Decision in this spec |
|---|---|---|
| F1 | A hidden choice → wrong `rm` | no hidden choice: `-w NAME` or the question in this directory; `workspace:` line, type-name confirm (5.7) |
| F2 | Directory in several workspaces | asks at a terminal, else names `-w NAME` (ADR 0083) |
| F3 | Input directories leak host secrets (`.env`) into sandbox | **decided**: secret patterns (`.env*` etc.) never copied, not overridable; extra excludes via `.zeroignore`; file summary on `up` (5.3) |
| F4 | Permission union: capability for repo A applies to repo B | **decided**: accepted, one token per forge per workspace; `zero -w NAME workspace inspect` prints its projects and capabilities (#117; was `zero status`) |
| F5 | Egress narrowing not live | closed: `zero up` replaces the rules (#52, #141) |
| F6 | Removed repo keeps unpushed work in sandbox | warn; token no longer covers it (5.5) |
| F7 | Uncommitted host changes silently missing in sandbox | built in #117: `zero up` prints a note with the file count when it makes a fresh checkout of a directory with uncommitted or untracked files |
| F8 | Name collisions in `/tmp/zero` (`a/api`, `b/api`) | built in #76: error, a workspace needs distinct directory names (no suffix) |
| F9 | Larger blast radius per workspace | only explicitly listed directories; docs |
| F10 | opencode multi-directory: one serve, sessions per directory | **verified 2026-11-16 (#73)**, opencode 2.2.6: one background service (port 4096) ran `opencode run` from two directories; each session has its own `location.directory`, each file landed in its directory. A directory without commits gets `projectID: global`. Not checked: the web UI project switcher |
| F11 | `zero vscode` multi-root | **verified 2026-11-16 (#74)**, VS Code 1.145.2: a generated `/tmp/zero/zero.code-workspace` with relative directory paths, opened with `code --file-uri vscode-remote://ssh-remote+<host>/tmp/zero/zero.code-workspace`; the git extension in the sandbox opened both repositories. Not checked: the Explorer by eye |
| F12 | Config edited by hand to invalid state | strict parse (KnownFields), clear error |

## 9. Out of scope

Web UI (later, on the same config); GitHub forge; syncing input directories back; renaming workspaces.

## 10. Implementation order (issues)

1. config.yaml + context resolution + `zero workspace` + `-c` + migration
2. multi-directory sandbox (repo directories, workspace policy block (ADR 0082), multi-project token)
3. input directories (copy, read-only, exclude list)
4. widening approval prompt
5. `zero ps` with orphans; unpushed check on `rm`
6. completion (instead of a picker TUI)
