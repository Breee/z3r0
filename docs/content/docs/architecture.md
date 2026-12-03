---
title: Architecture
weight: 6
description: How zero is built today, the parts and the paths between them.
---

zero is a set of processes on your machine plus one sandbox per workspace. The agent runs only in the sandbox; everything that holds access runs outside it.

```mermaid
flowchart TB
  you(["you"]) --> cli["zero"]
  cli -->|"start, stop, remove"| sb
  subgraph sb["Sandbox (OpenShell)"]
    agent["agent (untrusted)"] --> sup["supervisor"]
  end
  sup -->|"git push"| cp["zero-cp: push gate"]
  sup -->|"models"| models["AI model service"]
  sup -->|"API, allowed hosts"| net(["GitLab, hosts in the rules"])
  cp -->|"zero/&lt;workspace&gt; only"| gl(["GitLab"])
```

| Part | Runs as | Does |
|---|---|---|
| `zero` | login user | Commands and the workspace screen. Starts, stops and removes sandboxes through the `openshell` CLI and writes zero's state. |
| `zero-cp` | login user, systemd user unit | Push gate: allows a push only to `zero/<workspace>`. Renews GitLab access while a sandbox runs. Read-only UI and API on 127.0.0.1. |
| AI model service | container on the host | One model key per workspace; the sandbox never sees a provider key. |
| Sandbox service | dedicated system user | OpenShell gateways and their sandboxes. Holds the stored GitLab access and puts it into requests, so the sandbox only sees a placeholder. |
| Identity part | SPIRE server as login user, agent per container tool as system user | Gives each sandbox an identity; access is granted to it instead of being stored. See [Security](../security). |


## zero and the sandbox service

```mermaid
flowchart LR
  you(["you"]) --> cli["zero (commands, screen)"]
  cli --> os["openshell CLI"]
  os --> g1["gateway openshell (podman)"]
  os --> g2["gateway openshell-docker (rootless Docker)"]
  os --> g3["gateway openshell-vm (MicroVM)"]
  g1 & g2 & g3 --> sb["sandboxes"]
```

`zero` keeps each workspace's state in `~/.local/state/zero/zero-<workspace>` and its config in `~/.config/zero/config.yaml`. One gateway per container tool, run by the dedicated system user.

## Inside the sandbox

```mermaid
flowchart LR
  agent["agent"] --> sup["OpenShell supervisor"]
  sup -->|"rules allow"| out(["allowed hosts"])
  sup -.->|"refused"| x(["any other host"])
```

The supervisor applies the rules (file system, network proxy). Requests to GitLab carry a placeholder; the supervisor puts the real access in outside the agent's reach.

## Push gate (zero-cp)

```mermaid
flowchart LR
  sb["sandbox"] -->|"git push, host.openshell.internal:18095"| gate["push gate"]
  gate -->|"zero/&lt;workspace&gt; only, ci.skip added"| gl(["GitLab"])
  gate --> log["gate.log"]
  up["upkeep, every 10 min"] -->|"renews access"| gl
```

Every decision is written to `gate.log` in the workspace's state. The UI and API on 127.0.0.1:18097 are read-only.

## AI model service

```mermaid
flowchart LR
  sb["sandbox"] -->|"workspace key, :18096"| proxy["model proxy (LiteLLM container)"]
  proxy -->|"provider key"| prov(["model providers, own endpoints"])
```

The sandbox gets one key per workspace, limited to its models. Provider keys stay in the proxy container.

## Identity part (optional)

```mermaid
flowchart LR
  spire["SPIRE server + agent per container tool"] -->|"identity"| sup["supervisor"]
  sup -->|"/token, /token/forge"| cp["zero-cp"]
  sup -->|"git fetch and push with the granted token"| gate["push gate"]
  gate -->|"adds GitLab access"| gl(["GitLab"])
```

With `sudo zero install --identity` no access is stored in OpenShell: zero-cp grants the model key and the GitLab access to the sandbox's identity, and git fetch and push both go through the gate. Details: [Security](../security).

## Attack paths

Every path we found for an agent to do damage, with status and mitigation: [Attack paths](../attack-paths).

Where the access lives and what the agent cannot do: [Security](../security). Why it is built this way: [decisions (ADR)](https://github.com/Breee/z3r0/blob/main/docs/adr/README.md). Code layout and rules for changing it: [DEVELOPMENT.md](https://github.com/Breee/z3r0/blob/main/DEVELOPMENT.md). The target design beyond this version: [architecture documents](https://github.com/Breee/z3r0/blob/main/docs/architecture).
