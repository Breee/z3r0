# Architecture Decision Records

MADR format. One file per decision: `NNNN-<slug>.md`, front matter `status`, `date`, `deciders`, `requirements` (IDs from `docs/architecture/requirements.yaml`). Append-only: supersede, never rewrite. Numbers 0018–0019 were never assigned.

| ADR | Date | Decision | Requirements |
|---|---|---|---|
| [01](0001-openshell-is-the-runtime-substrate.md) | 2026-10-09 | OpenShell is the runtime substrate | Z-RULE-30 |
| [02](0002-ide-plugins-are-ux-only-never-a-security-boundary.md) | 2026-10-09 | IDE plugins are UX only, never a security boundary | Z-RULE-17 |
| [03](0003-sprint-01-targets-linux-rootless-podman-driver-fir.md) | 2026-10-09 | Sprint 01 targets Linux + rootless Podman driver first |  |
| [04](0004-podman-6-1-3-manual-install-is-required.md) | 2026-10-09 | Podman 6.1.3 (manual install) is required |  |
| [05](0005-hard-requirement-agent-is-never-root-and-cannot-us.md) | 2026-10-09 | Hard requirement: agent is never root and cannot use host Podman | Z-OS-3 |
| [06](0006-sandbox-breakout-full-compromise-of-the-gateway-s.md) | 2026-10-09 | Sandbox breakout = full compromise of the gateway's host user (gateway, KEK + provider secrets, podman, ~/.ssh) |  |
| [07](0007-foreign-key-exfil-c18-mitigated-by-a-openshell-que.md) | 2026-10-09 | Foreign-key exfil (C18) mitigated by (A) OpenShell query allowlist and/or (B) our own egress or LLM proxy that strips client auth and injects ours |  |
| [08](0008-opencode-runs-inside-the-sandbox-option-a.md) | 2026-10-09 | OpenCode runs inside the sandbox (Option A) |  |
| [09](0009-vs-code-copilot-chat-runs-via-remote-ssh-into-the.md) | 2026-10-09 | VS Code Copilot Chat runs via Remote-SSH into the sandbox (`openshell sandbox connect N --editor vscode`), not via a host extension |  |
| [10](0010-go-openshell-0-1-2-rootless-podman-is-the-z3r0-dev.md) | 2026-10-09 | GO: OpenShell 0.1.2 + rootless Podman is the Z3R0 dev-laptop sandbox |  |
| [11](0011-f03-closed-on-the-httpbin-poc.md) | 2026-10-15 | F03 closed on the httpbin PoC |  |
| [12](0012-zero-cli-is-go-stdlib-only-cmd-zero-internal-zero.md) | 2026-10-15 | `zero` CLI is Go (stdlib only, `cmd/zero`, `internal/zero`) |  |
| [13](0013-phase-1-reopened-with-sprint-04-f16-microvm-f18-sa.md) | 2026-10-16 | Phase 1 reopened with sprint 04 (F16 MicroVM, F18 sandbox build) before Phase 2 planning | Z-P0-8, Z-P0-9, Z-OS-7 |
| [14](0014-project-name-is-zero-z3r0-zero.md) | 2026-10-16 | Project name is `zero` (z3r0 = zero |  |
| [15](0015-one-driver-per-openshell-gateway-so-zero-runs-two.md) | 2026-10-16 | One driver per OpenShell gateway, so zero runs two gateways (`openshell` = podman/E1, `openshell-vm` = vm/E3) and selects by risk class via `zero up --vm` / `Z3R0_DRIVER` / repo `.z3r0.yaml` (arch §6.2 C0–C4→E1/E3) | Z-OS-7 |
| [16](0016-paperclip-and-openappa-are-candidate-layers-above.md) | 2026-10-16 | Paperclip and OpenAPPA are candidate layers above/inside zero, not replacements: Paperclip = orchestration (tasks/approvals/budget) driving an OpenShell sandbox via its SSH execution target |  |
| [17](0017-paperclip-is-the-candidate-operator-ui-for-zero-vi.md) | 2026-10-16 | Paperclip is the candidate operator UI for zero (via a `paperclip-plugin-zero` sandbox-provider plugin), instead of building our own UI |  |
| [20](0020-zero-mints-one-fine-grained-gitlab-token-per-sandb.md) | 2026-10-16 | zero mints one fine-grained GitLab token per sandbox from the user's glab session (`POST /user/personal_access_tokens`, granular scopes on the single project, expires next day, revoked on `zero rm`), stored only as an OpenShell provider credential | Z-INV-4, Z-P0-6, Z-P0-7 |
| [21](0021-the-dev-image-is-published-to-ghcr-io-ci-built-cos.md) | 2026-11-10 | The dev image is published to ghcr.io (CI-built, cosign-signed, digest-pinned) and pulled from there |  |
| [22](0022-gitlab-endpoint-in-profile-zero-gitlab-sets-allow.md) | 2026-11-10 | GitLab endpoint in profile `zero-gitlab` sets `allow_encoded_slash: true` (C36) |  |
| [23](0023-agents-never-push-container-images.md) | 2026-11-10 | Agents never push container images | Z-P0-8, Z-RULE-8 |
| [24](0024-runtime-dependency-devops-backbone.md) | 2026-11-10 | Damage minimization on a DevOps/GitOps backbone; runtime is a swappable dependency | Z-INV-1, Z-OS-7 |
| [25](0025-control-plane-basic-and-enterprise.md) | 2026-11-10 | One zero control plane, local (basic) or central (enterprise) — proposed | Z-INV-3, Z-INV-4, Z-INV-6 |
| [26](0026-glab-bearer-placement.md) | 2026-11-11 | glab sends the GitLab token as Bearer (GLAB_IS_OAUTH2) | Z-INV-1 |
| [27](0027-no-sync-back.md) | 2026-11-11 | No sync-back: git push is the only exit | Z-INV-1 |
| [28](0028-dev-image-digest-pin.md) | 2026-11-11 | Dev image CI-signed, pinned by digest, no host signature check yet | Z-INV-5 |
| [29](0029-copilot-in-sandbox.md) | 2026-11-13 | Host Copilot login bound as placeholder credential for opencode in the sandbox | Z-INV-1 |
| [30](0030-push-gate.md) | 2026-11-16 | Push gate: agent can only push its session branch | Z-INV-2, Z-INV-3 |
| [31](0031-zero-serve.md) | 2026-11-16 | zero serve: one host process for push gate and token upkeep | Z-INV-4, Z-INV-6 |
| [32](0032-openbao-credential-backend.md) | 2026-11-16 | OpenBao is the credential backend: opt-in storage now, brokering next | Z-INV-4, Z-INV-6 |
| [33](0033-trust-assumption-and-review.md) | 2026-11-16 | Trust assumption: sandbox and supervisor are trusted; review in the MR or the remote view | Z-INV-1, Z-INV-3, Z-INV-5 |
| [34](0034-agent-is-untrusted-pusher.md) | 2026-11-16 | The agent is an untrusted pusher, not a regular developer | Z-INV-1, Z-INV-2, Z-INV-5 |
| [35](0035-ci-skip-by-default.md) | 2026-11-16 | Agent pushes start no pipeline by default (`ci.skip`); `ci.run` opts in | Z-INV-1, Z-INV-2 |
| [36](0036-pause-and-token-lifetime.md) | 2026-11-16 | Pause ends a session; the token expiry date is only a backstop | Z-INV-4, Z-INV-6 |
| [37](0037-pairing-link-instead-of-password.md) | 2026-11-16 | opencode pairing link instead of a serve password | Z-INV-4 |
| [38](0038-glab-is-the-login.md) | 2026-11-16 | glab is the login; any GitLab host glab knows | Z-INV-3, Z-INV-4 |
| [39](0039-input-folders-read-only-bind-mount.md) | 2026-11-17 | Input folders are a filtered host copy, bind-mounted read-only | Z-INV-1, Z-INV-4 |
| [40](0040-zero-cp-service-binary.md) | 2026-11-18 | The service is the binary zero-cp, not the command zero serve | Z-INV-4, Z-INV-6 |
| [41](0041-repo-instructions-are-the-devops-process.md) | 2026-11-18 | Instructions in the repo are the DevOps process's job, not zero's | Z-INV-1, Z-INV-5 |
| [42](0042-manual-setuid-for-uniget-uidmap.md) | 2026-11-18 | Set setuid on uniget's newuidmap/newgidmap by hand until uniget is fixed | Z-INV-4 |
| [43](0043-mcp-through-shared-agentgateway.md) | 2026-11-23 | MCP tools go through one shared agentgateway that verifies the sandbox's SVID; opt-in addition | Z-INV-1..6 |
| [44](0044-merge-request-creation-needs-ci-run.md) | 2026-11-23 | The agent opens merge requests only where `ci.run` is granted; the push gate refuses push options | Z-INV-1, Z-INV-2 |
| [45](0045-ci-run-skips-while-the-branch-changes-the-pipeline-definition.md) | 2026-11-23 | With `ci.run` the push gate skips the pipeline while the session branch changes a pipeline definition file | Z-INV-1..3 |
| [46](0046-forge-egress-limited-to-the-workspaces-projects.md) | 2026-11-23 | The sandbox reaches the forge host for the workspace's projects only; the token profile has no endpoint; no MCP endpoint in the sandbox | Z-INV-1, Z-INV-2, Z-INV-5 |
| [47](0047-personal-fine-grained-token-stays.md) | 2026-11-24 | The sandbox token stays a fine-grained token of the developer; service account mode not tested, not built | Z-INV-2..4 |
| [48](0048-opencode-tui-runs-inside-the-sandbox.md) | 2026-11-25 | `zero opencode` and `zero run` start opencode inside the sandbox over ssh; `--web` for the browser | Z-INV-1, Z-INV-4 |
| [49](0049-zero-cp-is-the-one-front-door-one-config-file.md) | 2026-11-26 | zero-cp is the one front door; agents and workspaces are defined in one config file | Z-INV-1, Z-INV-2, Z-INV-3, Z-INV-4, Z-INV-6 |
| [50](0050-copilot-cli-runs-in-the-sandbox-with-the-login-zero-brings-in.md) | 2026-11-26 | `zero copilot` runs the GitHub Copilot CLI in the sandbox with the Copilot login zero already brings in | Z-INV-1, Z-INV-2, Z-INV-4 |
| [51](0051-opt-in-parts-run-under-docker-until-podman-has-health-checks.md) | 2026-11-26 | The opt-in parts run under Docker until the podman here runs health checks | Z-INV-1, Z-INV-5 |
| [52](0052-claude-code-runs-in-the-sandbox-through-the-model-proxy.md) | 2026-11-27 | `zero claude` runs Claude Code in the sandbox, through the model proxy only | Z-INV-1, Z-INV-2, Z-INV-4 |
| [53](0053-read-only-api-and-ui-on-their-own-loopback-port.md) | 2026-11-27 | zero-cp serves a read-only API and UI on a loopback port of their own; the model proxy's page is linked, not passed on | Z-INV-1, Z-INV-3, Z-INV-4 |
| [54](0054-a-workspace-can-name-its-default-model.md) | 2026-11-27 | A workspace can name its default model (`model:`), only with the model proxy; amends 48 | Z-INV-2 |
| [55](0055-workspace-tools-go-through-the-model-proxy-when-it-is-on.md) | 2026-11-27 | A workspace's tools go through the model proxy when it is on: one server entry and one tool-scoped token per workspace, list on the sandbox's key | Z-INV-1, Z-INV-2, Z-INV-4, Z-INV-6 |
| [56](0056-key-providers-behind-the-model-proxy.md) | 2026-11-27 | Providers with an API key behind the model proxy; the key comes from a command | Z-INV-2, Z-INV-4 |
| [57](0057-docker-as-a-runtime-chosen-by-one-setting.md) | 2026-11-27 | Docker as a runtime next to podman, chosen by one setting at install; rootful Docker offered with a plain danger warning; `openshell` user stays the default | Z-OS-3 |
| [58](0058-guided-first-run-and-a-workspace-list-built-with-charm.md) | 2026-11-28 | Guided first run (hosts, permissions, defaults) and a workspace list on bare `zero`; agent is the verb; built with Charm v2 | Z-INV-1 |
| [59](0059-k9s-style-workspace-screen.md) | 2026-11-28 | Bare `zero` opens a k9s-style workspace screen (top block with logo, table, filter, command, describe); actions run the normal commands; replaces the list of 0058 | Z-INV-1 |
| [60](0060-provider-interfaces-and-packages-by-component.md) | 2026-11-28 | Provider interfaces by requirement; packages by component | Z-INV-1, Z-INV-2 |
| [61](0061-a-runtime-per-workspace-one-gateway-per-runtime.md) | 2026-11-28 | A runtime per workspace; one gateway per runtime | Z-OS-3 |
| [62](0062-zeros-control-plane-signs-the-user-in-to-the-parts.md) | 2026-11-28 | Proposed: zero-cp is the OpenID provider that signs the user in to the parts | Z-INV-1 |
| [63](0063-openshell-0-1-10-images-from-quay-io-ai-openshell.md) | 2026-11-28 | OpenShell 0.1.10; its images from quay.io/ai-openshell allowed under podman (pin superseded by 73) | Z-OS-3 |
| [64](0064-the-system-user-is-called-zero-no-migration-code-before-release.md) | 2026-11-28 | The system user is called zero; no migration code or old-state guards before the first release | Z-OS-3 |
| [65](0065-guided-start-offered-continues-as-the-login-user.md) | 2026-11-29 | A guided start, offered; after setup the screen goes on as the login user | Z-INV-1 |
| [66](0066-tool-key-as-sandbox-identity-toward-agentgateway.md) | 2026-11-29 | Without SPIRE, a sandbox proves itself to agentgateway with a key that OpenShell holds (superseded by 68) | Z-INV-1, Z-INV-2, Z-INV-4, Z-INV-6 |
| [67](0067-the-web-ui-changes-only-settings-that-do-not-widen.md) | 2026-11-29 | Proposed: the web UI changes only settings that do not widen; it never approves a widening | Z-INV-1 |
| [68](0068-workload-identity-in-the-local-version-as-an-opt-in-part.md) | 2026-11-29 | Workload identity in the local version: SPIRE as an opt-in part, for credentials, requests and commits | Z-INV-1, Z-INV-3, Z-INV-4, Z-INV-6 |
| [69](0069-image-checking-is-the-hosts-choice-zero-makes-it-one-switch.md) | 2026-11-29 | Image checking is the host owner's choice; zero pins its own images and makes the allowlist one switch (amends 28, 63) | Z-INV-5 |
| [70](0070-git-fetch-and-push-through-the-gate-with-the-identity-part.md) | 2026-11-30 | With the identity part on, git fetch and push go through the gate, which holds the forge token | Z-INV-1, Z-INV-2, Z-INV-4, Z-INV-6 |
| [72](0072-own-litellm-endpoint-behind-the-model-proxy.md) | 2026-12-02 | The user's own LiteLLM is an endpoint behind zero's model proxy: global config, key command, one entry per model | Z-INV-1, Z-INV-4 |
| [71](0071-the-screen-is-the-main-interface.md) | 2026-12-08 | The screen is the main interface for managing workspaces (amends 59) | Z-INV-1 |
| [73](0073-openshell-and-spire-are-external-dependencies-host-setup-is-declarative-config.md) | 2026-12-14 | OpenShell and SPIRE are external dependencies; host setup is a root-owned declarative file /etc/zero/setup.yaml (supersedes the pin of 63, amends 61, 68) | Z-OS-3, Z-INV-1 |
| [74](0074-workspaces-in-own-files-config-written-with-comments.md) | 2026-12-14 | Workspaces may live in their own files; zero writes config with comments and keeps the user's (amends 49, 71) | Z-INV-1 |
| [75](0075-zero-touches-only-gitlab-tokens-it-minted.md) | 2026-12-16 | zero touches only GitLab tokens it minted: no administrator logins, owner and name checked before every revoke, a machine id in token names | Z-INV-1, Z-INV-4 |
| [76](0076-admin-login-is-the-users-choice-zero-touches-only-its-recorded-tokens.md) | 2026-12-16 | an administrator login is the user's choice (warning, Admin Mode recommended); zero touches only its own recorded tokens of the signed-in user, names with a random part | Z-INV-1, Z-INV-4 |
| [77](0077-workspace-id-fixed-name-free.md) | 2026-12-16 | a workspace has a fixed random ID for every technical name; its name is free text, mapping kept by zero in its state; rename keeps the sandbox | Z-INV-4 |
| [78](0078-zero-down-is-the-opposite-of-up.md) | 2026-12-16 | `zero down` is the opposite of `zero up` (stop and revoke; files stay); `pause` stays as its old name | — |
| [79](0079-cobra-for-the-command-line.md) | 2026-12-16 | accepted: the command line uses Cobra; Viper is not used; zero keeps its pass-through and help rules | — |
| [80](0080-the-directory-picks-the-workspace-by-a-remembered-choice.md) | 2026-12-18 | superseded by 83: the directory picks its workspace by a remembered choice | 0077 (current) |
| [83](0083-the-workspace-is-named-with-w.md) | 2026-12-24 | accepted: the workspace is named with -w; a directory in several workspaces asks once per command, nothing remembered | Z-OS-3 |
| [81](0081-zero-install-manages-the-microvm-gateway.md) | 2026-12-18 | zero install manages the opt-in MicroVM gateway; interactive install always asks for sandbox services | Z-OS-3, Z-INV-1 |
| [86](0086-api-authentication-and-authorization.md) | 2026-12-28 | proposed: the API authenticates principals (OIDC PKCE, BFF session, service accounts, workloads, API keys, local peer) and authorizes per workspace with viewer, operator, owner roles and scopes | Z-INV-1, Z-INV-4, Z-OS-3 |
| [85](0085-zero-api-is-local-and-described-by-openapi.md) | 2026-12-27 | proposed: the zero API is described by OpenAPI and is transport-neutral | Z-OS-3, Z-INV-1 |
