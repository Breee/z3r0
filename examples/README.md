---
title: "Examples"
description: "Copy-ready workspace entries for common use cases: a policy for each stack, CI and merge requests, GitLab tools, MCP servers and the AI model service."
---

# Examples

Each folder holds a `config.yaml` with one workspace entry. Each file loads as it is (`zero config check`). Copy the entry into `~/.config/zero/config.yaml`, under `workspaces:`, and change the `directories:` line to your checkout.

Replace the `directories:` path with your own. Keep the rest unless a README says otherwise.

A `policy:` block replaces the defaults: a block with no `capabilities:` gets none. So each stack example lists the six default read and push capabilities again, in full. Only the question at first run gives the defaults, and only when a workspace has no `policy:` block at all.

| Example | What it shows |
|---|---|
| [`go-project`](go-project/config.yaml) | A Go workspace: module proxy and checksum database allowed |
| [`node-project`](node-project/config.yaml) | An npm workspace: npm registry allowed |
| [`python-project`](python-project/config.yaml) | A Python workspace: PyPI allowed |
| [`rust-project`](rust-project/config.yaml) | A Rust workspace: crates.io allowed |
| [`ci-run`](ci-run/config.yaml) | Pushes start pipelines (`ci.run`) |
| [`merge-requests`](merge-requests/config.yaml) | Opening merge requests (`gitlab.mr.create`, with `ci.run`) |
| [`gitlab-tools`](gitlab-tools/README.md) | Choosing the GitLab MCP tools of a workspace |
| [`ai-model-service`](ai-model-service/README.md) | Running the agent through the AI model service |
| [`mcp-readonly`](mcp-readonly/README.md) | Read-only MCP servers through zero's relay |

The [policy page](../../docs/content/docs/policy.md) has the meaning of each capability.
