# Backlog cleanup plan (2026-12-24)

Plan only. No issue was closed or edited. Base: origin/main.

## Counts

- close-done: 8
- close-not-planned: 0
- keep: 80
- leave: 0

No issue matched the not-planned criteria (`zero ctx use`, `zero switch`, `.zero/policy.yaml`, `zero stop`, `-c` directory picking) in its title or body.

## Decisions

| # | Title | Phase | Labels | Decision | Evidence / reason |
|---|---|---|---|---|---|
| #14 | F13 — Egress / LLM proxy | Phase 2 | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #18 | F18 — Sandbox-scoped container build | Sprint 04 openshell-completion | type:feature, status:blocked, req:Z-P0-8, req:Z-P0-9 | keep | Open; no merged code proving completion; phase per milestone |
| #20 | C02: Platform — Landlock/seccomp are Linux-only; macOS/Windows gaps unknown. | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #24 | C06: Host — Podman user socket = full user authority. Agent must never reach it (proved in F0 | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #25 | C07: Host — AppArmor userns exception for /usr/local/bin/podman (mirrors Ubuntu's podman prof | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #27 | C09: OpenShell — `sandbox exec` uses login shell; image `ENV PATH` is lost (golang image: pas | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #28 | C10: OpenShell — `sandbox upload <dir> <dest>` creates `<dest>/<basename>`; respects .gitigno | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #29 | C11: OpenShell — `/proc/mounts` in sandbox leaks host paths (`/home/<user>/.local/share/conta | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #30 | C12: Image — setuid binaries (`su`, `passwd`) present in golang image; neutralised by NoNewPr | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #32 | C14: OpenShell — `sandbox delete` is async; re-creating the same name immediately can fail (h | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #33 | C15: OpenShell — Credential rewrite only for HTTP the proxy inspects; `tls: skip`/non-HTTP en | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #34 | C16: sandbox DNS is synthetic (198.18.0.0/15); tools that validate resolved IPs or need real DN | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #35 | C17: (medium): placeholder laundering. Proxy resolves the placeholder in query, ANY header (not | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #36 | C18: (high): foreign-key exfil. Agent sends its own/attacker key (Authorization, X-Api-Key, ?ap | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #37 | C19: (inherent): every allowed endpoint is an exfil channel (data in query/path/body). Only mit | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #40 | C22: (medium): no disk quota; sandbox writes to host disk (overlay + workspace volume). Agent c | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #41 | C23: (low): memory exhaustion OOM-kills the sandbox (exit 137, phase Error, no restart). Host s | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #42 | C24: (inherent, containers): shared host kernel, version visible → exploit hints. Mitigation: | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #44 | C26: (medium): login user holds the gateway mTLS client key. Breakout as login user = full gate | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #45 | C27: (high, extends C17): real agent proven (PoC04 attack.sh): injected AGENTS.md makes agent c | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #46 | C28: (medium): Copilot via Remote-SSH: GitHub/Copilot auth token is used by the VS Code server  | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #47 | C29: (low): default policy blocks `/dev/pts` → VS Code/Copilot terminal `forkpty` fails. Need | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #51 | C33: (medium, upstream): openshell 0.1.4 podman driver no longer provides the /sandbox mount (s | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #56 | C39: 2026-11-10 — (low, upstream) `opencode mcp list` prints "No MCP servers configured" alth | Phase 1 | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #58 | upstream: opencode-server-remote-directory | Phase 1 | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #60 | upstream: openshell-foreign-credential-passthrough | Phase 1 | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #61 | upstream: openshell-policy-update-symlink | Phase 1 | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #66 | upstream: openshell-multi-placement-credential | Phase 2 | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #67 | upstream: uniget podman quadlet/rootlessport musl-linked (C45) | Phase 2 | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #92 | Deep use cases and flows for the identity and credential broker (100+ users, multiple teams) | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #110 | Input provenance: forge content from non-members is not handed to the agent unmarked | - | status:blocked, type:security | keep | Open; no merged code proving completion; phase per milestone |
| #111 | C52: no agent-read-only files in a sandbox without bind mounts | - | type:caveat, status:blocked | keep | Open; no merged code proving completion; phase per milestone |
| #112 | upstream: openshell-read-only-upload (C52) | - | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #113 | Gateway bind mounts let a client with the gateway key read the gateway user's files (P32, P33) | - | status:blocked, type:security | keep | Open; no merged code proving completion; phase per milestone |
| #120 | C53: uniget podman ships no systemd units, zero install fails | - | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #121 | C54: uniget CLI drops setuid of newuidmap/newgidmap | - | type:caveat | keep | Open; no merged code proving completion; phase per milestone |
| #122 | upstream: uniget-cli-setuid (C54) | - | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #124 | Merged gitops change points a lower environment at live data (P37) | - | type:security | keep | Open; no merged code proving completion; phase per milestone |
| #125 | Write the gitops/devops manifesto: practices zero assumes | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #129 | Evaluate OpenAPPA as opt-in data-flow guardrail for DSGVO | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #133 | Evaluate Warden as the access broker for an enterprise setup (GitLab, git, Kubernetes, LLM, MCP) | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #136 | Publish the user documentation with GitHub Pages | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #146 | Command names: stop, ctx use, ctx remove vs ctx rm (needs decision) | - | type:enhancement | close-done | Resolved by ADR 0080 and minimal command surface, merged in b735a00 (#274) |
| #153 | Personal opencode config in the sandbox (models first, then the rest) | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #154 | upstream: opencode web UI has no link that opens a folder or session | - | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #165 | Editing in the UI: the web UI writes the same config file | - | type:feature, status:blocked | keep | Open; no merged code proving completion; phase per milestone |
| #174 | upstream: uniget podman is built without systemd support, container health checks never run | - | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #178 | MCP tools of a workspace without the model proxy: agentgateway path, sandbox identity in the local version | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #179 | Identity provider for zero: one sign-in for the zero UI and the parts behind it | - | type:feature, status:blocked | keep | Open; no merged code proving completion; phase per milestone |
| #186 | GitHub as a forge: push gate, token, issues and pull requests | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #189 | Does gitlab.mr.create need ci.run? Revisit ADR 0044 where the agent cannot change the pipeline definition | - | status:blocked, type:security | keep | Open; no merged code proving completion; phase per milestone |
| #190 | Provider interfaces defined by requirements; internal/zero split into packages by component | - | type:enhancement | keep | Open; no merged code proving completion; phase per milestone |
| #193 | First use is clear to someone who has never used zero: guided start | - | status:blocked, type:enhancement | keep | Open; no merged code proving completion; phase per milestone |
| #197 | Own sandbox images; zero writes no image policy by default, strict list as one switch | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #198 | upstream: openshell-token-grant-basic-auth (C66) | - | type:upstream | keep | Open; no merged code proving completion; phase per milestone |
| #200 | Sign sandbox commits through zero-cp with a key per session | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #201 | zero trace answers workspace, human, sandbox and time for a commit | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #203 | zero ui: detail view, activity, all actions and reasons for every part | - | type:enhancement | keep | Open; no merged code proving completion; phase per milestone |
| #207 | Use my own LiteLLM instance as a model provider | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #208 | Live check of switching the identity part off and back on | - | type:enhancement | keep | Open; no merged code proving completion; phase per milestone |
| #209 | Remove GitLab and other secrets from pass and system-setup scripts | - | type:security | keep | Open; no merged code proving completion; phase per milestone |
| #211 | Verify the development guide: docs build, live test commands, gofmt | - | type:enhancement | close-done | Refreshable dev VM and current Go toolchain, merged in b25c8a7 (#211) |
| #223 | zero install does not download SPIRE; external SPIRE server in /etc/zero/setup.yaml | - | type:feature | close-done | External SPIRE and /etc/zero/setup.yaml per ADR 0073, merged in 4b15ad6 and c2d4081 (#222) |
| #224 | Setup guide + setup.sh: install zero's dependencies (uniget first), optional /etc/zero/setup.yaml | - | type:enhancement | keep | Open; no merged code proving completion; phase per milestone |
| #225 | Package zero for uniget (uniget install zero) | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #227 | Gateways you run yourself (managed: false) and the workspace gateway: key | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #229 | zero install starts a gateway on a port another process holds; refuse first and name the process | - | type:bug | close-done | Installer gateway port preflight, merged in 5876184 (#229) |
| #230 | One branch per merge request: zero/<topic>, a sandbox updates only the branches it created | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #232 | zero lists every user's GitLab tokens when glab is an admin; orphan sweep could revoke other people's zero tokens | - | type:security | close-done | GitLab token listing limited to own tokens, merged in 555e26d and 9995f7b (#232) |
| #233 | Hard rule: never expose real URLs or internals | - | type:enhancement | close-done | Hard rule in AGENTS.md, merged in b578c1d (#233) |
| #234 | zero touches only GitLab tokens it minted itself: refuse admin logins, check the owner before every revoke, a machine id in the token name | - | type:security | keep | Open; no merged code proving completion; phase per milestone |
| #235 | zero auth: one sign-in per model provider, zero's gateway as the only path, allowed models in config, generated agent config | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #236 | Administrator logins: warn and recommend Admin Mode; zero touches only its own recorded tokens of the signed-in user | - | type:security | keep | Open; no merged code proving completion; phase per milestone |
| #239 | glab in the sandbox knows its GitLab host and skips the update check | - | type:enhancement | close-done | glab gets GITLAB_HOST and no update check, merged in 89e8fb1 (#239) |
| #244 | The directory picks its workspace: one question, remembered per directory (ADR 0080) | - | type:enhancement | keep | Feature in progress; ADR 0080 proposed (25c1f59), handed over by #245 |
| #245 | Handover: build the directory-picks-workspace change (#244, ADR 0080) | - | type:enhancement | keep | Handover for #244 (directory-picks-workspace branch, not touched here) |
| #246 | Priorities: what is up now (P0 to P3) | - | type:enhancement | keep | Priorities issue; phases groundwork merged in 1f02b08 |
| #247 | Support the integrated OpenShell daemon package | - | type:enhancement | keep | Task B: install check in disposable VM |
| #248 | upstream: Update the uniget OpenShell package to 0.1.14 | - | type:upstream, status:blocked | keep | Open; no merged code proving completion; phase per milestone |
| #249 | Install and verify the OpenShell MicroVM gateway | - | type:enhancement | keep | Task B: install check in disposable VM (ba6a72d is implementation; not closed until checked) |
| #250 | Prove OpenCode on AX and Agent Substrate | - | type:feature | close-done | OpenCode on AX proof, merged in 8a0b834 (#250) |
| #251 | Evaluate an opt-in AX sandbox backend | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #252 | Provide OpenCode terminal and browser access through ATE | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #253 | Map zero credential and policy guarantees to AX | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #254 | Map zero workspace lifecycle to AX Tasks | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #255 | Define AX installation and exposure operations | - | type:feature | keep | Open; no merged code proving completion; phase per milestone |
| #257 | Aws credential helper | - | - | keep | Open; no merged code proving completion; phase per milestone |
| #270 | Share and sync workspace definitions from Git | - | type:enhancement | keep | Open; no merged code proving completion; phase per milestone |

## EXAMPLES

Counts: close-done 8, close-not-planned 0, keep 80, leave 0.

Close as done (not run; after review):
```bash
gh issue close 146 -R Breee/z3r0 --reason completed --comment 'Resolved by ADR 0080 / #274 (b735a00)'
gh issue close 223 -R Breee/z3r0 --reason completed --comment 'ADR 0073, merged 4b15ad6 and c2d4081 (#222)'
gh issue close 229 -R Breee/z3r0 --reason completed --comment 'Preflight merged in 5876184'
gh issue close 232 -R Breee/z3r0 --reason completed --comment 'Merged in 555e26d and 9995f7b'
gh issue close 233 -R Breee/z3r0 --reason completed --comment 'AGENTS.md rule merged in b578c1d'
gh issue close 239 -R Breee/z3r0 --reason completed --comment 'Merged in 89e8fb1'
gh issue close 211 -R Breee/z3r0 --reason completed --comment 'Merged in b25c8a7'
gh issue close 250 -R Breee/z3r0 --reason completed --comment 'Merged in 8a0b834'
```

Close as not planned (none): `gh issue close N -R Breee/z3r0 --reason 'not planned' --comment 'Superseded by ADR xxxx / #244 / #274'`

Re-list after cleanup: `gh issue list -R Breee/z3r0 --state open --limit 100 | wc -l` (expected 80).
