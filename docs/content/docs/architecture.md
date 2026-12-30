---
title: Architecture
weight: 90
description: "How zero is built today: the processes, the sandbox, the push gate, the model proxy and the identity part."
---

zero runs a sandbox per workspace. The agent runs only inside the sandbox. Everything that holds access runs outside it, on your machine.

## Overview

```mermaid
flowchart TB
  you(["you"]) --> zero["zero (commands and screen)"]
  zero --> sb["sandbox (agent)"]
  sb -->|"git push"| gate["zero-cp: push gate"]
  sb -->|"model requests"| proxy["AI model service"]
  sb -->|"API and allowed hosts"| net(["GitLab and hosts in the rules"])
  gate -->|"zero/&lt;workspace&gt; only"| gl(["GitLab"])
```

| Part | Runs as | Does |
|---|---|---|
| `zero` | your login user | Commands and the workspace screen. Starts, stops and removes sandboxes and writes zero's state. |
| `zero-cp` | your login user, systemd user unit | Push gate, token renewal, read-only UI and API. |
| AI model service | container on the host | Holds the provider keys. The sandbox gets one key per workspace. |
| Sandbox service | dedicated system user | OpenShell gateways and the sandboxes. |
| Identity part | SPIRE server (login user) and agents (system user) | Optional. Gives each sandbox an identity and grants access to it. |

## zero and the sandbox service

```mermaid
flowchart LR
  zero["zero"] --> cli["openshell CLI"]
  cli --> g1["gateway openshell (podman)"]
  cli --> g2["gateway openshell-docker (rootless Docker)"]
  cli --> g3["gateway openshell-vm (MicroVM)"]
```

One gateway per container tool (`internal/sandbox/openshell/openshell.go`). `zero` keeps its config in `~/.config/zero/config.yaml` and each workspace's state in `~/.local/state/zero/<ID>`. The ID is fixed and names the sandbox, its providers and tokens; the workspace name is only the user's (ADR 0077), mapped in `~/.local/state/zero/workspaces.yaml`.

## Inside the sandbox

```mermaid
flowchart LR
  agent["agent"] --> sup["OpenShell supervisor"]
  sup -->|"rules allow"| ok(["allowed hosts"])
  sup -.->|"refused"| no(["other hosts"])
```

The supervisor applies the file system and network rules. Requests to GitLab carry a placeholder, not the real access. The real access is put into the request outside the sandbox.

## Push gate (zero-cp)

```mermaid
flowchart LR
  sb["sandbox"] -->|"host.openshell.internal:18095"| gate["push gate"]
  sb -->|"host.openshell.internal:18097, MCP paths only"| mcpl["MCP relay listener"]
  sb -->|"host.openshell.internal:18098, model paths only"| llml["model relay listener"]
  llml -->|"the personal LiteLLM endpoint, host trust store"| lite(["external LiteLLM"])
  gate -->|"zero/&lt;workspace&gt; only"| gl(["GitLab"])
  gate --> log["gate.log"]
  up["token renewal, every 10 min"] --> gl
```

- Pushes are allowed only to `zero/<topic>`: create a free branch, then update only the branches the workspace created (ADR 0085; the record is on the host). `ci.skip` is added to each push.
- Every decision is written to `gate.log` in the workspace's state directory.
- The API is on the user's Unix socket `$XDG_RUNTIME_DIR/zero/zero-cp.sock` (ADR 0096): owned by the user, same-uid peers only, no browser (Origin refused). It is not on TCP.

## AI model service

```mermaid
flowchart LR
  sb["sandbox"] -->|"workspace key, the endpoint"| proxy["external LiteLLM (llm.example.com)"]
  proxy -->|"provider key"| prov(["model providers"])
```

zero runs no proxy. The LiteLLM is an external endpoint, signed in by `zero auth login litellm` (`internal/model/litellmauth`); the sandbox's rule names that endpoint's host and port. The provider keys stay in the proxy; the sandbox only sees its own workspace key, limited to its models.

## Identity part (optional)

```mermaid
flowchart LR
  spire["SPIRE server and agents"] -->|"identity of the sandbox"| sup["supervisor"]
  sup -->|"/token (model key), /token/forge (GitLab token)"| cp["zero-cp"]
  sup -->|"git fetch and push"| gate["push gate"]
  gate -->|"adds the granted GitLab token"| gl(["GitLab"])
```

Enabled with `sudo zero install --identity`, disabled with `--no-identity`. With the part on, no GitLab access is stored in OpenShell. zero-cp grants the model key and the GitLab token to the sandbox's identity, and git fetch and push both go through the gate. Details: [Security](../security/#with-the-identity-part).

## Further reading

- [Attack paths](../attack-paths/): every path found for an agent to do damage, with status and mitigation.
- [Security](../security/): what the agent has and cannot do.
- [Decisions (ADR)](https://github.com/Breee/z3r0/blob/main/docs/adr/README.md): why it is built this way.
- [DEVELOPMENT.md](https://github.com/Breee/z3r0/blob/main/DEVELOPMENT.md): code layout and rules for changing it.
- [Architecture documents](https://github.com/Breee/z3r0/blob/main/docs/architecture): the target design beyond this version.
