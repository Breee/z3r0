---
title: Architecture
weight: 6
description: How zero is built today, the parts and the paths between them.
---

zero is a set of processes on your machine plus one sandbox per workspace. The agent runs only in the sandbox; everything that holds access runs outside it.

```mermaid
flowchart LR
  subgraph host["Your machine (login user)"]
    cli["zero<br/>CLI and screen"]
    cp["zero-cp (service)<br/>push gate :18095<br/>token upkeep every 10 min<br/>read-only UI :18097"]
    proxy["AI model service<br/>LiteLLM :18096"]
    id["identity part (opt-in)<br/>SPIRE server and agents"]
    state[("zero state<br/>~/.local/state/zero")]
  end
  subgraph svc["Sandbox service (OpenShell, system user)"]
    gw["gateway per container tool<br/>podman · Docker · MicroVM"]
    subgraph sb["Sandbox of a workspace"]
      sup["supervisor<br/>rules, network proxy,<br/>puts access into requests"]
      agent["agent<br/>opencode · copilot · claude<br/>(untrusted)"]
    end
  end
  gitlab["GitLab"]
  hosts["hosts in the rules"]

  cli -- "openshell CLI" --> gw
  gw --> sb
  cli --- state
  cp --- state
  agent --> sup
  sup -- "API, access added" --> gitlab
  sup -- "allowed hosts only" --> hosts
  sup -- "models" --> proxy
  sup -- "git push (and fetch with the identity part)" --> cp
  cp -- "checked push, access added" --> gitlab
  cp -- "renews short-lived access" --> gitlab
  id -. "identity of each sandbox" .-> sup
```

| Part | Runs as | Does |
|---|---|---|
| `zero` | login user | Commands and the workspace screen. Starts, stops and removes sandboxes through the `openshell` CLI and writes zero's state. |
| `zero-cp` | login user, systemd user unit | Push gate: allows a push only to `zero/<workspace>`. Renews GitLab access while a sandbox runs. Read-only UI and API on 127.0.0.1. |
| AI model service | container on the host | One model key per workspace; the sandbox never sees a provider key. |
| Sandbox service | dedicated system user | OpenShell gateways and their sandboxes. Holds the stored GitLab access and puts it into requests, so the sandbox only sees a placeholder. |
| Identity part | SPIRE server as login user, agent per container tool as system user | Gives each sandbox an identity; access is granted to it instead of being stored. See [Security](../security). |

Where the access lives and what the agent cannot do: [Security](../security). Why it is built this way: [decisions (ADR)](https://github.com/Breee/z3r0/blob/main/docs/adr/README.md). Code layout and rules for changing it: [DEVELOPMENT.md](https://github.com/Breee/z3r0/blob/main/DEVELOPMENT.md). The target design beyond this version: [architecture documents](https://github.com/Breee/z3r0/blob/main/docs/architecture).
