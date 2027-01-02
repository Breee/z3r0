# Developing zero

This guide is for people who change zero's code, docs or tests, with or without an AI agent. It covers the architecture, the layout, the build and test loop, the rules, and how a change goes from issue to merge. The rules for coding agents are in [AGENTS.md](AGENTS.md); they apply to people too.

For using zero, read the user guide in `docs/` (Hugo site) or `docs/spec/cli.md`.

## 1. What zero is

zero runs AI coding agents in sandboxes on a developer's machine. The agent gets a copy of the workspace's repositories and only the GitLab access, model access and network hosts its rules allow. Work leaves the sandbox through one path: `git push` to `zero/<workspace>`, checked by a push gate.

Core invariants (full list: `docs/architecture/02-core-security-invariants.md`):

- The agent is never root and cannot reach the host's container tool or the host's files.
- The agent never holds a real secret. It sees placeholders; the real value is put into the request outside the sandbox.
- Pushes are limited to the session branch. The gate refuses everything else.
- Every access is time-limited and revoked by `zero down` / `zero rm`.

zero is a control layer. It does not implement the sandbox itself: that is [OpenShell](https://github.com/NVIDIA/OpenShell), driven through its `openshell` CLI (ADR 0001).

## 2. Architecture

### 2.1 Processes and what they run in

The diagram and the table of parts are on the site: [Architecture](https://breee.github.io/z3r0/docs/architecture/) (source `docs/content/docs/architecture.md`; change it with the code). In short: `zero` (`cmd/zero`, `internal/zero`) and `zero-cp` (`cmd/zero-cp`, systemd user unit: push gate 127.0.0.1:18095, MCP relay listener 127.0.0.1:18097 (MCP paths only, #468), token upkeep every 10 minutes, the API on the Unix socket `$XDG_RUNTIME_DIR/zero/zero-cp.sock`, ADR 0096) run as the login user; the CLI and the TUI are clients of that socket for every sandbox action and read (up, down, rm, ps, logs, workspace inspect, workspace rename, workspace rm of a workspace with a sandbox); `zero doctor` and `zero workspace create NAME|add|drop` stay in-process (ADR 0096); the `openshell` CLI (the host's, 0.1.12 or newer, ADR 0073) talks to one gateway per container tool; the agent runs only in the sandbox, behind OpenShell's supervisor.

### 2.2 Packages

| Path | What it does |
|---|---|
| `cmd/zero` | CLI entry point: argument parsing (`args.go`), command dispatch (`cli.go`), the TUI start (`zero` without a command) |
| `internal/zero/api.go`, `client.go`, `sock.go` | the API of zero-cp (routes, operations, confirm, errors) and its client; the socket (ADR 0096) |
| `cmd/zero-cp` | the zero service entry point; takes no arguments |
| `internal/zero` | everything the commands do: sandbox lifecycle (`zero.go`, `commands.go`), workspace screen (`tui*.go`), push gate (`gate.go`, `forward.go`), forge tokens (`forge.go`, `token.go`), model proxy (`modelproxy.go`), identity (`identity.go`), doctor (`doctor.go`), screen header parts and their probes (`parts.go`), policy (`policy.go`, `policy.yaml`), first run (`firstrun.go`, `tutorial.go`), service (`serve.go`) |
| `internal/core` | shared types and interfaces: `Runtime`, `Token`, state root, helpers, command execution (`core.Sh`, `core.Passthrough`) |
| `internal/sandbox/openshell` | the one implementation of the sandbox runtime: all `openshell` calls, gateway names, profiles |
| `internal/agent/{opencode,copilot,claude}` | how each agent is started inside the sandbox and what guidance it gets |
| `internal/forge/gitlab` | GitLab: remote parsing, `glab` login checks, project access |
| `internal/model/litellm` | the AI model service (LiteLLM-style endpoint): keys and grants |
| `internal/gate` | the wire format of the push gate (`wire.go`) |
| `internal/policy` | policy file handling: approval, first-run defaults |
| `internal/workspace` | workspace configuration `~/.config/zero/config.yaml`, names |
| `internal/install` | `zero install` (`install.sh`, sudo steps: system user, gateways, service units, identity) |
| `internal/guidance` | instructions and host files injected into the sandbox (`hostfiles/`) |

Rule of thumb: the sandbox runtime is reached through `internal/sandbox/openshell`, agents through `internal/agent/*`, GitLab through `internal/forge/gitlab` (rule G2, including its current exceptions).

The screen (`tui*.go`) is a client of the API (ADR 0096): it imports none of `internal/policy`, `internal/workspace` or `internal/sandbox/openshell`, and reads what it shows from the answers of `/v1` (`WorkspaceRow`, `Overview`, the first-run plan). `TestTUIImportsNoInternalLogic` in `internal/zero/tuiboundary_test.go` enforces this with no allowlist; a planted import makes it fail. The CLI's own list of allowed imports is in `cmd/zero/boundary_test.go`.

#### Conformance suites (#400)

A conformance suite exists only for an interface that exists in code today; none is invented ahead of the type it would test:

| Interface | Go type | Conformance suite | Real implementation | Fake |
|---|---|---|---|---|
| sandbox provider | `core.SandboxProvider` (`internal/core/interfaces.go`) | `internal/sandbox/conformance` | `internal/sandbox/openshell` | `internal/sandbox/fake` |
| forge | `core.ForgeHost` (`internal/core/forge.go`) | `internal/forge/conformance` | `internal/forge/gitlab` | `internal/forge/fake` (GitHub (`internal/forge/github`) does not mint tokens yet (#186) and is excluded from the suite until it does) |
| operations (part of the client API) | `ops.Operations` (`internal/ops/ops.go`) | `internal/ops/conformance` | `ops.New()` (also the fake: there is no other backend) | — |

The client API has no Go interface, so its suite (#498) is not an interface suite. `TestConformanceClientAPI` in `internal/zero/api_conformance_test.go` runs the live handler against `docs/api/openapi.yaml`: each answer uses a status the spec declares for that operation, each error code is in the spec's list, and each success body has the schema's required fields. A second HTTP server would have no consumer, so the suite has one implementation.

"node" and "storage" as named in #400's original scope have no interface type in code: only LOCAL mode is built, and there is no storage interface distinct from `ops.Operations` and the workspace config file. A conformance suite for a type that does not exist would test nothing, so none is written (decision in #498).

Run every suite: `go test -count=1 ./internal/sandbox/... ./internal/forge/... ./internal/ops/... ./internal/zero/... -run Conformance -v`.

### 2.3 Where state lives

| What | Where | Who writes |
|---|---|---|
| workspace definitions | `~/.config/zero/config.yaml` | `zero workspace` |
| per-sandbox state | `$XDG_STATE_HOME/zero/<ID>` (default `~/.local/state/zero/<ID>`); name→ID in `~/.local/state/zero/workspaces.yaml` (ADR 0077) | zero (login user) |
| sandbox name | workspace ID `z-<12 hex>` (legacy `zero-<name>`) | zero |
| system user and runtimes | `/var/lib/zero/user`, `/var/lib/zero/runtimes` | `sudo zero install` |
| identity marker and CA | `/var/lib/zero/identity/on`, `/var/lib/zero/identity/` | `sudo zero install --identity` |
| per-sandbox gate log | `<state>/gate.log` (JSON lines) | zero-cp |
| API socket | `$XDG_RUNTIME_DIR/zero/zero-cp.sock` (dir 0700, socket 0600; no fallback without `XDG_RUNTIME_DIR`) | zero-cp (ADR 0096) |
| operations of the API | the server's memory (lost on restart) | zero-cp |
| policy of a workspace | the `policy:` block of the workspace in `~/.config/zero/config.yaml` (read from the host, never from the sandbox; ADR 0082) | user |

Per-sandbox state files you will meet: `ssh.conf` (how to reach the sandbox), `gateway` (the sandbox's gateway), `port`, `gate.key` (URL key of the push gate), `gate.log`, `caps` (capabilities granted), `forge`, `forge.path`, `forge.secret`, `forge.grant` and other `forge.*` (GitLab access, ADR 0020 and 0070), `models.*` (AI model access), `identity.id` (identity, ADR 0068), `policy.yaml`, `policy.sha`, `policy.approved` (approved policy), `lock`.

### 2.4 Gateways and runtimes

Sandbox runtimes (ADR 0015, 0010): one OpenShell gateway per container tool or VM.

| Runtime flag | Gateway | Use |
|---|---|---|
| default / `--podman` | `openshell` | rootless Podman (E1) |
| `--docker-rootless` | `openshell-docker` | rootless Docker |
| `--docker` | `openshell-docker-root` | Docker (root daemon) |
| `--sandbox-backend vm`, `sandbox_backend: vm` or `Z3R0_DRIVER=vm` | `openshell-vm` | MicroVM (E3); no pause |

A workspace's runtime is fixed at its first start (`zero rm` to change) and stored in `<state>/gateway`. Each `openshell` call must reach that gateway (rule G1).

### 2.5 Access and identity

- **GitLab access**: zero mints one fine-grained token per sandbox from the user's `glab` login (ADR 0020). It is stored as an OpenShell provider credential, or, with the identity part, kept in zero state and added by the gate (ADR 0070).
- **Push gate**: the sandbox's git talks to zero-cp. zero-cp accepts pushes only to `zero/<workspace>` and branches below it, refuses push options the sandbox sends (such as `ci.skip`; it adds `ci.skip` itself), and logs every decision to `gate.log`.
- **Model access**: the sandbox sees a placeholder key; the model proxy adds the real key (`modelproxy.go`, ADR 0025, ADR 0068 point 4).
- **Identity part** (opt-in, ADR 0068): SPIRE issues each sandbox an identity; grants go to that identity. Off by default; `sudo zero install --identity` turns it on.
- **Commit signing**: not built; designed in ADR 0068 point 5, tracked in #200.

Sign-in and credentials (one login per service, keyring by default, zero mints per workspace): `docs/architecture/credentials-and-login.md`. Adding a service: skill `.opencode/skills/add-integration/SKILL.md`.

### 2.6 Architecture documents

- `docs/content/docs/architecture.md` — what is built (diagram, on the site).
- `docs/architecture/` — the target design, not all built (arc42 layout, C4 context, requirements in `requirements.yaml`). Start with `README.md`.
- `docs/adr/` — decisions (68 today), MADR format. `docs/adr/README.md` lists them.
- `docs/spec/` — the CLI and workspace behaviour as specified.
- `docs/attack-paths.md` — the attack paths (P01…) and their status.
- `docs/content/` — the user guide (Hugo).

## 3. Repository layout

```
cmd/                 binaries (zero, zero-cp)
internal/            all Go packages (section 2.2)
images/dev/          dev image of the sandbox (built by .github/workflows/dev-image.yml, cosign-signed, pushed to ghcr.io)
scripts/             host setup helpers for the gateways and sandboxes (sandbox-up.sh, gateway-*.sh, podman-*.sh)
tests/               live attack and containment checks, run against a running sandbox (section 6.3)
pocs/NN-name/        proofs of concept, numbered; each has a README with the result and a run script
docs/                user guide (Hugo), ADRs, architecture, specs, attack paths
ai-docs/             planning and tracking for agents: sprints, caveats, upstream bug drafts
.github/             issue templates, CI workflow
bin/                 build output (ignored by git)
```

## 4. Build, run, test

### 4.1 Requirements

- Go (version in `go.mod`, currently 1.26).
- OpenShell 0.1.12 or newer (`openshell`, `openshell-gateway`, a driver per container tool), owned by root, e.g. `uniget install openshell` (since 2026-12-15 with the gateway and drivers) or the OpenShell package. zero does not install it (ADR 0073); `zero doctor` shows what install recorded.
- For live runs: rootless Podman or rootless Docker, `glab` logged in to gitlab.com, `jq`, `curl`, `ssh`.
- For docs: Hugo extended 0.166.0, the version `.github/workflows/docs.yml` uses (the theme is pinned in `docs/go.mod`; Hugo 0.173 fails to render this theme, hextra v0.13.0).

Nothing here is optional for a live test. Unit tests need only Go.

### 4.2 Commands

Prefer a disposable KubeVirt VM for development, installation and risky tests; see [Disposable development VM](docs/development-vm.md). `scripts/dev-vm create NAME` creates it and copies this working tree to `/home/ubuntu/zero-src` in the guest; `scripts/dev-vm copy NAME` refreshes an existing guest from the current tree, and `scripts/dev-vm ssh NAME` and `scripts/dev-vm delete NAME` connect and clean up.

```sh
make build          # bin/zero and bin/zero-cp
make test           # gofmt -l check, go vet ./... and go test -count=1 ./...
go test ./internal/zero -run TestHostSSHConfig   # one test
bin/zero            # the workspace screen
bin/zero doctor     # check the host setup (without sudo)
make install        # sudo bin/zero install: installs the system parts
sudo bin/zero install --identity   # enable the identity part
bin/zero up         # start the sandbox of the current workspace
hugo --source docs --panicOnWarning   # docs build: must print no warning
hugo server --source docs             # preview at http://localhost:1313/z3r0/; published by .github/workflows/docs.yml
```

After you change `cmd/zero-cp` or the code it runs, the installed service keeps the old binary until you run `sudo bin/zero install` again. Check that the installed binary is the new one with `cmp bin/zero-cp /usr/local/bin/zero-cp`.

`scripts/zero` builds `bin/zero` when a Go file is newer than the binary, then runs it. Use it for quick runs.

### 4.3 Tests

| Kind | Where | Runs | Needs a live sandbox |
|---|---|---|---|
| unit | `*_test.go` next to the code | `go test ./...` | no |
| gate and token | `internal/zero/zero_test.go`, `token_test.go` | `go test ./internal/zero` | no (fake state dirs) |
| TUI frames | `internal/zero/*_test.go` (`parts_test.go`, `tui*_test.go`) | `go test ./internal/zero` | no; they check text in ANSI-stripped frames at 120x30, 80x24, 50x18 |
| attacks | `tests/attacks/*.sh` (`forge.sh`, `egress.sh`, `exfil.sh`, `gateway.sh`, `resources.sh`, `info.sh`, `run.sh`) | `tests/attacks/forge.sh <sandbox-name>` | yes; PASS means blocked; prints `fails: 0` |
| containment | `tests/containment/run.sh`, `tests/breakout/blast-radius.sh` | by hand | yes |
| k8s | `tests/k8s/` | by hand, see its README | yes |
| PoCs | `pocs/NN-name/run.sh` | per PoC | depends; each README says |

Rules for tests:

- A behaviour change needs a test that fails without it. Keep fixtures in the test or in `tests/fixtures/`.
- Frame tests check that the text is there at each size; they do not compare golden files.
- A live check must show its decisive output in the issue (section 7), not only "passed".

### 4.4 Debugging

- `bin/zero logs` / `bin/zero -w <workspace> logs -f` — agent log inside the sandbox.
- `~/.local/state/zero/<ID>/gate.log` — every gate decision as JSON lines (`decision`, `reason`, `ref`, `identity`).
- `zero-cp` logs to the journal: `journalctl --user -u zero-cp`.
- `openshell --gateway <name> sandbox list` — what the gateway runs.
- `zero doctor` — host checks, one line each with the fix named.
- Never change `OPENSHELL_GATEWAY` by hand to get around an error: find the call that used the wrong gateway (section 5, rule G1).

## 5. Principles and rules for code

Principles first. People use zero every day; each issue's GOOD is checked against these:

- **P1 — standards and best practice.** Use the platform's and the tool's convention before inventing one: system settings in `/etc`, state in `/var/lib`, user settings in XDG, services as systemd units, third-party tools from a package manager (SPIRE too: `uniget install spire`).
- **P2 — modular.** One job per package and per function; the CLI, the screen and install call the same code (G4). One way to set a thing; a second way needs a reason in an ADR.
- **P3 — secure by design.** Least privilege. Only root decides what root or the service user runs: such paths come from root-owned files and are refused when others can write them. Fail closed (G6, one documented exception).
- **P4 — easy to use.** The default works with no configuration. Daily commands do not change for a setup option. Every error says the command that fixes it (G7).
- **P5 — simple to understand.** `zero doctor` shows the effective setup and where each value came from (target of #222). One concept per word; no option whose effect needs the source to explain.

These rules come from bugs we hit. Follow them.

- **G1 — name the gateway on every call.** Target: each `openshell` call passes the gateway of its sandbox and nothing relies on the process-wide `OPENSHELL_GATEWAY` variable, because goroutines change it. Each call names its gateway via `--gateway` (#205).
- **G2 — one package per external tool.** `openshell` is called only from `internal/sandbox/openshell`, `glab` only from `internal/forge/gitlab`.
- **G3 — no hidden hand-over** (target of #203, not yet done everywhere). A screen action runs `zero` as a child process without a terminal and shows its result in place. Only the agent (`o`) takes the terminal. Commands that ask a question on the terminal get a flag (`--yes`, `-y`, `--approve`) for the other path.
- **G4 — one function per action.** The CLI command and the screen action call the same function. Do not write the action twice.
- **G5 — the sandbox never sees a real secret.** A value that is a credential goes to the gate, a provider credential or the model proxy, never into a file, environment variable or log line inside the sandbox. Logs name the token's ID or path, never its value.
- **G6 — fail closed.** On an error in a gate, policy or identity check, refuse. Do not fall back to the stored credential silently. The identity-off path is the only documented fallback (ADR 0070).
- **G7 — errors name the fix.** Every error and `doctor` FAIL line says the command that fixes it, e.g. `run: sudo zero install --identity`.
- **G8 — the host decides the policy.** The workspace's `policy:` block is read from the host config, never from the sandbox or a repo (ADR 0082). A change to it needs approval (`zero up --approve`).
- **G9 — no workarounds.** If something upstream (OpenShell, glab, gh, podman, GitLab) blocks you, stop and record it (section 7.4). Do not relax a check, add a retry that hides the error, or disable a policy to get through.
- **G10 — no dead code, no TODO left in a merged change.** Track the open point in an issue and name it in the issue body.

Style:

- Go standard library first (ADR 0012); the direct third-party modules are the Charm libraries for the TUI (`charm.land/*`). Module updates need a note in the PR.
- `gofmt` clean; `go vet ./...` clean.
- Comments say why, not what. Keep them short and only where the code does not say it.
- Names: a workspace has a free-text `<name>` (≤100 chars, no control characters, no space at either end, not starting with `-`; `ValidName`) and a fixed ID `z-<12 hex>` (legacy `zero-<name>`), mapped in `~/.local/state/zero/workspaces.yaml`; its sandbox is `<ID>`; its branch is `zero/<ID>` (legacy `zero/<name>`) (ADR 0077).
- User-facing words: container tool, sandbox service, GitLab sign-in, access, rules, AI model service (see `docs/AGENTS.md`).

## 6. How to change zero

### 6.1 Make a change

1. Find the issue. Every change has one (section 7). If none exists, open one first.
2. Read the architecture or ADR for the area. If a decision changes, write a new ADR (`docs/adr/NNNN-slug.md`, next free number, MADR front matter). Do not rewrite an accepted ADR; supersede it.
3. For a new external tool or an upstream behaviour: read its docs and `--help` first, then build a PoC in `pocs/NN-name/` with a README and `run.sh`, and only then code (the research-before-build rule).
4. Change the code, the tests, and the docs the change touches (section 8). Same commit series.
5. Run `make test` and the relevant live checks.
6. Commit with `<what> (#N)`; **always push every commit to `origin main` immediately**, including work awaiting review. Pushing does not close an issue or replace PROOF/REVIEW.

### 6.2 Add a command

1. Add the case in `cmd/zero/main.go` (`switch` on the first argument) and the flags in `cmd/zero/args.go`; `args_test.go` covers the parsing.
2. Put the logic in `internal/zero` as a function that takes an `io.Writer` for output and returns an error (see `Sandbox.Status`, `Sandbox.Logs`).
3. If the screen also runs it, call the same function from `tui*.go` (rule G4).
4. Update `docs/content/docs/commands.md` (the usage text must match `bin/zero help`) and `docs/spec/cli.md`.

### 6.3 Add an agent

Agents are in `internal/agent/<name>` (reference: `internal/agent/opencode`). There is no registry: wire the new one where the others are imported (`internal/zero/commands.go`, `modelproxy.go`) and add its command in `cmd/zero/main.go`. Each agent declares how it starts in the sandbox, which guidance files it reads, and what it needs from the sandbox. Test that it starts with `zero <agent>` in a live workspace and quote the result.

### 6.4 Change the sandbox, the gate or the identity part

These areas touch the security invariants. Before you change them:

- read ADR 0030 (push gate), 0068 (identity), 0070 (git through the gate),
- run `tests/attacks/forge.sh <sandbox-name>` before and after; the result must stay `fails: 0`,
- add rows for the new behaviour to `tests/attacks/forge.sh` when a path is closed,
- update `docs/content/docs/security.md` and `docs/attack-paths.md` (next free P-number for a new path).
- the sandbox must reach neither the API socket nor any port but the gate: `tests/attacks/sandbox-api.sh` checks it from inside the sandbox; run it in z207 before and after.
- the sandbox must reach neither the API socket nor any port but the gate: `tests/attacks/sandbox-api.sh` checks it from inside the sandbox; run it in z207 (`scripts/dev-vm ssh NAME`) before and after.

### 6.5 Change the installer

`internal/install/install.sh` runs as root through `sudo zero install`. It creates the system user and writes the gateways' config and the service units. It installs no OpenShell: `install.go` checks the host's first (`internal/setup`, ADR 0073) and passes the paths in. zero installs no SPIRE; it uses the root-owned binaries that `setup.yaml` or PATH name (ADR 0073). Keep it idempotent: a second run must change nothing it does not have to. Test with `sudo bin/zero install` and again with `--identity` / `--no-identity`; check `zero doctor` after each.

### 6.6 Change the docs

The user guide is `docs/content/docs/*.md` (Hugo, Hextra theme). Rules are in `docs/AGENTS.md`. Build with `hugo --source docs --panicOnWarning`; it must print no warning. Check internal links to `blob/main` paths:

```sh
grep -o 'blob/main/[^)]*' docs/content/docs/*.md | cut -d: -f2 | sed 's#blob/main/##' | sort -u | while read -r f; do [ -e "$f" ] || echo "missing $f"; done
```

Quote command output only from a run of the current build.

## 7. Issues, proof and review

- Work is tracked in GitHub issues `Breee/z3r0` and the project "zero" (https://github.com/users/Breee/projects/2). Milestones are not used.
- Types (one `type:` label): `feature`, `enhancement`, `bug`, `security`, `caveat`, `upstream`. Templates: `.github/ISSUE_TEMPLATE/`.
- Each issue body has:
  - **GOOD**: the quality bar.
  - **DONE**: checkable criteria.
  - **PROOF plan**: the commands that show each DONE item.
- Project fields: Status (Backlog → Todo → In Progress → Review → Done), Phase (1–6 and Track, see `ai-docs/phases.md`), Severity for bug, security and caveat.
- Board rules:
  - Every new issue gets a Phase on creation. Unsure → `Track`.
  - Closing an issue or merging a PR sets Status = Done. Leave Sprint unused.
  - Status reports start with `make board-check` and only cover the current phase.
  - When a phase exits, its leftovers move to the next phase in the same change.
  - `make board-check` must pass before a PR is opened.

### 7.1 Closing an issue

1. Post one closing comment (the only comment an agent posts on the issue), short, with the proof and the review:
   ```
   PROOF
   commits: abc123, def456
   $ <command>
   <decisive output>
   REVIEW
   reviewer: <who> → <findings and what was done about each>
   ```
2. Set Status Done, then `gh issue close <n>`.

Status, progress and findings go into the issue body or the PR, not into comments. Review means a second person (or a fresh reading against the issue body, not the author's memory) checks each GOOD and DONE item against the code and the live result.

### 7.2 Commits

- Subject line: `<what> (#N)`, imperative, short. Body only when the why is not obvious.
- One logical step per commit; the tests pass at every commit.

### 7.3 Decisions

A decision that changes architecture, a security invariant or a user-visible default becomes an ADR before the code. Accepted ADRs are append-only.

### 7.4 Upstream limits

When an upstream component (OpenShell, podman, glab, gh, GitLab, opencode) blocks the work:

1. Write a caveat in `ai-docs/caveats.md` (C-number) with the exact symptom and versions.
2. Look upstream: is there a newer version that fixes it (try it in a throwaway PoC); an open issue or PR (link it); else write a report draft in `ai-docs/upstream/<project>-<slug>.md`.
3. Tell the maintainers and let them decide. A documented but unsafe option is used only after an ADR approves it.

## 8. Docs that must change with the code

| Change | Update |
|---|---|
| command, flag, output | `docs/content/docs/commands.md`, `docs/spec/cli.md` |
| capability, default, policy | `docs/content/docs/policy.md`, `policy.DefaultCaps`, `gitlab.Caps` must agree |
| protection, open point, access | `docs/content/docs/security.md` (tables), `docs/attack-paths.md` |
| decision | new ADR in `docs/adr/` and the index in `docs/adr/README.md` |
| parts, processes, paths between them | `docs/content/docs/architecture.md` (diagram) |
| target design | `docs/architecture/` (the relevant file) |
| install step | `docs/content/docs/getting-started.md` |
| sign-in, token for a tool | `docs/content/docs/commands.md` (auth rows), `docs/content/docs/policy.md` (`mcp_tokens`), ADR 0110 |
| this guide | `DEVELOPMENT.md` and `AGENTS.md` |

## 9. Checklist before you open a pull request

- [ ] An issue exists with GOOD and DONE; the commits reference it.
- [ ] A PR that changes user-visible behaviour has an EXAMPLES section (first in the description) showing up to 5 decisive lines of real output of the new behaviour, cuts marked ….
- [ ] `gofmt -l internal cmd` prints nothing; `make test` passes.
- [ ] New behaviour has a test that fails without it.
- [ ] Live checks needed by the change ran; the output is in the issue.
- [ ] No new `openshell` call outside `internal/sandbox/openshell` or `glab` call outside `internal/forge/gitlab`; no new use of `OPENSHELL_GATEWAY` (G1, G2).
- [ ] No secret value in a log, file or sandbox; the logs name IDs.
- [ ] Errors name the fix.
- [ ] Docs in section 8 are updated; `hugo --source docs --panicOnWarning` is clean.
- [ ] `bin/zero-cp` rebuilt; the installed service reinstalled if the service changed.

## 10. Glossary

- **workspace** — a named set of host directories with one sandbox, one rule set and one GitLab access.
- **sandbox** — the OpenShell sandbox that runs the agent for one workspace (named by the workspace ID, `z-<12 hex>`; legacy `zero-<name>`).
- **gateway** — the OpenShell service that runs sandboxes for one container tool or VM (`openshell`, `openshell-docker`, `openshell-vm`).
- **runtime** — the container tool or VM a workspace uses (podman, docker-rootless, docker, vm).
- **gate** — the push gate in zero-cp: the only way work leaves the sandbox.
- **zero-cp** — the zero service (control plane) of the login user.
- **identity part** — the opt-in SPIRE-based identity layer (ADR 0068).
- **policy** — the `policy:` block of a workspace in zero's config: network, capabilities, tools (ADR 0082).
- **PoC** — a numbered proof in `pocs/` that shows a research claim before code relies on it.
- **caveat (C-number)** — a known upstream or design limit in `ai-docs/caveats.md`.
- **attack path (P-number)** — a documented way for the agent to cause damage, in `docs/attack-paths.md`.
