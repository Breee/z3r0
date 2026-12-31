---
status: accepted (Superseded by ADR 0082 for policy source)
date: 2026-11-26
deciders: bree
requirements: [Z-INV-1, Z-INV-2, Z-INV-3, Z-INV-4, Z-INV-6]
---

# 0049 — zero-cp is the one front door; agents and workspaces are defined in one config file

> Superseded by ADR 0082 for policy source: the workspace config holds the policy, not `.zero/policy.yaml`.

## Context

zero today isolates an agent and gates its pushes. The goal is wider: people define agents and workspaces with models, instructions, skills and tools in one place, and zero applies them with the same security rules. PoC 15 (tools behind agentgateway), PoC 17 and 18 (models, tools and guardrails through LiteLLM) and the evaluations in `ai-docs/tool-eval-litellm.md` and `ai-docs/tool-eval-k8s-agent-runtimes.md` showed what the parts can do. This ADR fixes the shape for the local version (#157). Nothing in it is built except what the core already has.

## Decision

1. **One front door.** `zero-cp` is the only service a sandbox talks to besides the forge. It decides and hands out (identity checked, tool list, token per request); the traffic goes from the sandbox to the part under an egress rule, and zero-cp does not do the part's work. Today it holds the push gate, the token upkeep and the decision log. It gains an API, a model path and a tool path.
2. **Parts stay separate containers and are opt-in.** Models and guardrails: LiteLLM. Tools: agentgateway (ADR 0043). Secrets: OpenBao, else the host keyring. The core runs unchanged with none of them switched on.
3. **One config file, declarative.** `config.yaml` holds `agents` and `workspaces`. A session is one workspace in one sandbox with one or more agents. An agent is a role: model, instructions, skills, tools, capabilities. The harness (opencode, VS Code, Claude Code, Copilot CLI) decides how an agent shows up.
4. **Three faces, one API.** YAML files, the CLI with a terminal UI, and a web frontend all use the zero-cp API. The YAML stays the source of truth; a UI writes the same file.
5. **Each field has one enforcement point outside the sandbox.** Model: model proxy. Tools: tool gateway. Capabilities: forge token and push gate. Network: egress rule. Instructions and skills: a read-only folder.
6. **Layers only narrow.** Operator limits, then shared definitions, then the repository, then the person. A wider setting needs approval, as `.zero/policy.yaml` does today.
7. **No credential in any config file or in the sandbox.**
8. **Presets name the default.** A preset is a named set of the existing layers. First ones: `gitlab-developer` (today's default) and `k8s-reader` (not built, needs #123).
9. **Instructions and skills are plain files.** zero copies them into the sandbox read-only and tells the harness where they are. No part behind the front door is needed for them.

## Consequences

- Build order, each as its own issue: instructions and skills from the config; model path through zero-cp; read-only UI; tool path; editing in the UI.
- zero-cp becomes the single thing to compromise. It must stay small. A compromised zero-cp can mint and revoke the forge tokens of every workspace, let any push through, change the decision log and the config, and hand any workspace's token to a part.
- A compromised model proxy holds the provider logins and sees every prompt and answer. A compromised tool gateway sees every tool call, and whoever holds its key can ask zero-cp for a workspace's token (PoC 15). A compromised secret store holds everything stored in it. None of them can reach into a sandbox or past the push gate.
- Packaging: one compose file with a profile per part, images by digest, ports on 127.0.0.1 (`docs/spec/agents-and-workspaces.md`). Shown with Docker only so far (C57).
- The API and UI get a listener of their own; the gate port is reachable from sandboxes.
- LiteLLM needs Postgres for keys and its UI. Its key for a sandbox stays outside the sandbox: a provider per sandbox, bound to the proxy endpoint, and the sandbox holds a placeholder (PoC 20, #170; built in #162).
- Open: whether agents with different rights share one sandbox (they would share files, network and token); shared definitions from a pinned git repository; operator limits file.
- Running agents on Kubernetes is out of scope here; the local version comes first.
- Amended 2026-11-27 (#172, PoC 22): tool lists per workspace go on the sandbox's LiteLLM key when the model proxy is on (always a list or `no-mcp-servers`); agentgateway (ADR 0043) stays the way without LiteLLM. Skills stay plain files; the LiteLLM Skills Hub is not used. Cost: Z-INV-4 holds for this path only once the key is a placeholder outside the sandbox (PoC 20, #162); a record per call with workspace and tool (Z-INV-3) is not shown yet (#164).
- Amended for #565 (owner-approved): `skills:` may also name a folder below zero's skill download folder, `~/.local/state/zero/skills` (`$XDG_STATE_HOME/zero/skills`). Only that folder is added to the allowed roots, checked after symlinks are resolved: a path that resolves outside it, a symlink in it that points elsewhere, and any other folder under the state folder are refused. `directories:` and the secret-name rule are unchanged. Instructions are not allowed there.
- Amended 2026-11-27 (#162): a sandbox's key belongs to the proxy's admin user (the Copilot login is tied to it), and such a key may call the proxy's admin API. Seen in a run: with it the sandbox listed keys and made a new one. The egress rule now allows only the model list and the model calls (`/v1/models`, `/v1/chat/completions`, `/v1/responses`, `/v1/messages`, `/v1/embeddings`); everything else is refused outside the sandbox (403 in a run). Keys of a user without admin rights stay open as a second layer.
