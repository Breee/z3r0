---
title: Architecture
weight: 90
description: "The parts of zero and how they connect."
---

The agent runs only inside its sandbox. Everything that holds access runs outside it, on your machine.

```mermaid
flowchart TB
  you(["you"]) --> zero["zero (commands and screen)"]
  zero --> sb["sandbox (agent)"]
  sb -->|"git push"| gate["zero-cp: push gate"]
  sb -->|"model requests"| proxy["LiteLLM (optional)"]
  sb -->|"API and allowed hosts"| net(["GitLab and hosts in the policy"])
  gate -->|"zero/&lt;workspace&gt; only"| gl(["GitLab"])
```

| Part | Runs as | Does |
|---|---|---|
| `zero` | your user | commands and the workspace screen; starts, stops and removes sandboxes |
| `zero-cp` | your user, systemd user unit | push gate, token renewal, the local API on a Unix socket |
| OpenShell gateways | a dedicated system user | one per container tool; they run the sandboxes |
| identity part (optional) | SPIRE, if turned on | gives each sandbox an identity that grants its access |

- The push gate accepts pushes only to `zero/<topic>` and adds `ci.skip` to each push. Every decision is written to `gate.log`.
- The API is the user's Unix socket `$XDG_RUNTIME_DIR/zero/zero-cp.sock`, reachable by your user only.
- Your state is in `~/.config/zero/` (config) and `~/.local/state/zero/` (per-workspace state, keyed by a fixed ID that the workspace name maps to).

The sandbox's supervisor applies the file-system and network rules. A request to GitLab carries a placeholder; the real access is added outside the sandbox, by the gate or the model relay.

## Further reading

- [Security](../security/): what the agent has and cannot do
- [Attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md): every path found for an agent to do damage, with its status
- [Decisions (ADR)](https://github.com/Breee/z3r0/blob/main/docs/adr/README.md): why it is built this way
