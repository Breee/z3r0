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

Where the access lives and what the agent cannot do: [Security](../security). Why it is built this way: [decisions (ADR)](https://github.com/Breee/z3r0/blob/main/docs/adr/README.md). Code layout and rules for changing it: [DEVELOPMENT.md](https://github.com/Breee/z3r0/blob/main/DEVELOPMENT.md). The target design beyond this version: [architecture documents](https://github.com/Breee/z3r0/blob/main/docs/architecture).
