# PoCs

Small proofs, one per feature. Each script prints `PASS` / `FAIL` / `GAP` / `INFO` lines,
exits 0 when all checks pass, and cleans up after itself (except 05).

Prereqs: host setup from `ai-docs/sprints/01-openshell-eval/F01-openshell-baseline/review.md`.

| PoC | Proves | Run |
|---|---|---|
| 01-openshell-baseline | F01: rootless sandbox, non-root, `go test` passes | `pocs/01-openshell-baseline/run.sh [name]` |
| containment | F02: hostile-agent probes are blocked | `tests/containment/run.sh` |
| 03-credential-placeholder | F03: env holds a placeholder; proxy injects the real secret only at the bound endpoint (needs internet) | `pocs/03-credential-placeholder/run.sh` |
| 04-opencode-in-sandbox | F04: OpenCode inside the sandbox does edit → go test → commit | `pocs/04-opencode-in-sandbox/run.sh [name] [model]` |
| 04-opencode-in-sandbox (attack) | F04: agent runs containment probe + prompt injection via `AGENTS.md`; GAP C27 | `pocs/04-opencode-in-sandbox/attack.sh [model]` |
| 04b-host-plugin | F04: host OpenCode, plugin routes `bash` into sandbox; `read` still on host (GAP) | `pocs/04b-host-plugin/run.sh [model]` |
| 05-vscode-remote | VS Code Remote-SSH into sandbox, Copilot egress scoped to vscode-server, pty works. Leaves sandbox running | `pocs/05-vscode-remote/run.sh [name]` + manual Copilot prompts |
| 11-dev-image | F11: dev image has go/opencode/git/rg on PATH, no setuid, non-root. Needs `scripts/build-dev-image.sh` | `pocs/11-dev-image/run.sh [name]` |
| 08-spire-podman | #83: SPIRE attests each sandbox supervisor on podman (per-sandbox JWT-SVID); agent cannot reach the socket | manual, see `pocs/08-spire-podman/README.md` |
| 09-zero-cp | #90: zero-cp grants a token only to a registered sandbox SPIFFE ID; supervisor injects it, agent never sees it | `OPENSHELL_SRC=… pocs/09-zero-cp/run.sh` (needs PoC 08 environment) |
| 10-openbao | #88: gateway stores provider credentials in OpenBao (vault driver), not in its database; fails closed for new credentials/sandboxes when OpenBao is down | `BAO=… pocs/10-openbao/run.sh` |
| 11-push-service | #93: host push proxy forwards only the session branch; direct push to gitlab.com denied by OpenShell | `BIND=127.0.0.1 pocs/11-push-service/run.sh` |
| 12-openbao-broker | #98: GitLab web login gives an OpenBao identity; refresh token in OpenBao mints and revokes a fine-grained per-sandbox token | `BAO=… pocs/12-openbao-broker/run.sh` (interactive) |
| 13-agentgateway | #127: agentgateway serves MCP tools only to a registered sandbox SPIFFE ID; tools allowed per sandbox, no token in the sandbox | `OPENSHELL_SRC=… AGENTGATEWAY=… pocs/13-agentgateway/run.sh` (needs PoC 08 environment) |
| 14-k8s-mcp | #128: one shared agentgateway calls the Kubernetes MCP server with each session's own ServiceAccount token (from zero-cp, per request); no cluster credential in the sandbox | `… pocs/14-k8s-mcp/run.sh` (needs PoC 08 environment and the kind cluster of `tests/k8s`) |
| 17-litellm | #156: LiteLLM v1.110.3 runs as one container without a database; 1.36 GB image, 17-26 s start, about 630 MiB idle; with Postgres for the web UI 36 s and about 780 MiB; GitHub Copilot as backend answered (each user connects in the web UI) | `COMPOSE="docker compose" pocs/17-litellm/run.sh` |
| 18-litellm-sandbox | #158: opencode in a sandbox reaches Copilot models and MCP tools through LiteLLM with one key; model list rendered from `/v1/models`, tool list per key (needs Postgres), mail address masked, blocked word refused; findings: the key is readable in the sandbox, a key of the admin user without tool list sees every tool | `COMPOSE="docker compose" pocs/18-litellm-sandbox/run.sh` |
| 19-podman-healthcheck | #169: the podman installed with uniget never runs a health check by itself (built without the `systemd` build tag), so a compose service waiting for `service_healthy` never starts; the check by hand works, Docker runs it | `pocs/19-podman-healthcheck/run.sh` |
| 20-model-key-placeholder | #170: the sandbox's LiteLLM key can stay outside the sandbox: endpointless profile, provider attached to the running sandbox, `credential_binding` on the model proxy endpoint; curl, opencode and the Copilot CLI answer with the placeholder as Bearer; `x-api-key` is refused | `pocs/20-model-key-placeholder/run.sh` |
| 21-opencode-model-discovery | #171: opencode finds no model of the LiteLLM proxy by itself (vLLM, Ollama, LM Studio discovery all list none); the list zero writes stays; the proxy reports token limits per model that zero can write into it | `pocs/21-opencode-model-discovery/run.sh` |
| 22-litellm-tools-skills | #172: LiteLLM gives each key its own tool list and its own skills, by API and database only; skills stay plain files, tool lists go on the key when the model proxy is on | `pocs/22-litellm-tools-skills/run.sh` |
| 23-copilot-cli-proxy | #173: the Copilot CLI in a sandbox answers and uses tools through the model proxy with the sandbox's key, no GitHub login in the sandbox; the model must be named | `pocs/23-copilot-cli-proxy/run.sh` |
| 24-claude-code-proxy | #166: Claude Code in a sandbox answers through the model proxy with the placeholder key, no Anthropic login; model name taken as written; 9 PASS | `pocs/24-claude-code-proxy/run.sh` |
| 25-zero-ui | #163: LiteLLM's web UI loads below a sub-path behind one loopback port a sandbox cannot reach; signing in from that port needs Enterprise (C59) | `pocs/25-zero-ui/run.sh` |
| 26-default-model | #176: a `model` line in opencode's user config is the default and a repository's config wins; Copilot CLI and Claude Code take a default model too | `pocs/26-default-model/run.sh` |
| 27-mcp-on-proxy-key | #164: yes. MCP servers in the LiteLLM config, tool list per key and changed on a living key, GitLab's endpoint behind the proxy with the token kept there; open: one upstream token per server entry, no record per tool call | `pocs/27-mcp-on-proxy-key/run.sh` |
| 28-second-provider | #177: a second provider is one entry in the proxy config (`PROVIDER/*`, key from the environment); model list read from the provider; missing key = error at the first call, proxy still starts | `pocs/28-second-provider/run.sh` |
| 29-docker-runtime | #167: yes. OpenShell 0.1.8 runs a sandbox under Docker, rootless and rootful: agent not root, unlisted host refused, containers unprivileged with all capabilities dropped, read-only input mount works (rootless needs Docker 29.10 for sources on nosuid filesystems, C60); rootful means the socket is root on the host; zero's own flow not run on Docker | `pocs/29-docker-runtime/run.sh` |
| 30-docker-gateway-user | #167: yes. Gateway under the `openshell` user with Docker: own rootless daemon (22 PASS), or the system daemon through group `docker` (19 PASS); input folder under `/var/lib/zero/input` readable, not writable; rootful: workload runs with host uid 1000 | `sudo pocs/30-docker-gateway-user/run.sh`, `sudo MODE=rootful pocs/30-docker-gateway-user/run.sh` |
| 31-cli-first-run-and-tui | #185: yes. Charm v2 (huh, bubbletea, lipgloss): first-run questions with detected hosts and safe permissions pre-selected, Enter three times keeps the defaults, no questions without a terminal; workspace list with one key per action; both testable through a pseudo terminal | `pocs/31-cli-first-run-and-tui/run.sh` |
| 32-k9s-style-tui | #181: yes. A k9s-style screen with bubbletea v2 and lipgloss v2: header with context, key hints and the zero logo, framed table, filter, command line, describe and help views; fits 100x24 down to 50x18; `zero rm` keeps its own confirmation through `tea.ExecProcess`; frames testable without a terminal | `pocs/32-k9s-style-tui/run.sh` |
| 33-github-forge | #186: not run yet, needs a GitHub App the account owner makes in the browser (`setup.sh`). `run.sh` then checks an installation token: one repository, few permissions, one hour, revocable, git over https, workflow files refused. |
| 34-gvisor-runtime | #180: no. A sandbox does not start under gVisor (`/proc/self/status is missing CapAmb`, C64); the podman and Docker drivers have no OCI runtime setting |
| 35-two-gateways | #180: yes. Two gateways (podman, rootless Docker) run side by side, each with its own sandboxes; `--gateway` picks one per call. Run as the login user, not as installed units |
| 36-one-sign-in | #179: yes. A small OpenID provider (authorize, token, user info) signs the user in to LiteLLM's page: no typed login, admin role, typed login off. LiteLLM keeps a UI key in a cookie that page scripts can read. Test provider approves everyone; own throwaway proxy. |
| 37-tool-key | #178: yes. Without SPIRE and without the model proxy: one random key per sandbox, held by OpenShell and bound to the gateway's address, is the sandbox's identity toward a shared agentgateway. The gateway asks an authz server (zero-cp stand-in) per request and gets the workspace's GitLab token and tool list. 35 checks pass; the gateway needs no key of its own |
