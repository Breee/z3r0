---
title: "Examples"
description: "One example per use case: a policy file, a workspace config, or a command."
---

# Examples

Each folder is one use case. Copy the `policy:` block from its `policy.yaml` into the workspace in `~/.config/zero/config.yaml`.

| Use case | What it shows |
|---|---|
| [`go-project`](go-project/policy.yaml) | A Go repository with the default policy plus its module hosts |
| [`node-project`](node-project/policy.yaml) | An npm repository |
| [`python-project`](python-project/policy.yaml) | A Python repository |
| [`rust-project`](rust-project/policy.yaml) | A Rust repository |
| [`ci-run`](ci-run/policy.yaml) | Pushes start pipelines (`ci.run`) |
| [`merge-requests`](merge-requests/policy.yaml) | Opening merge requests (`gitlab.mr.create` with `ci.run`) |
| [`gitlab-tools`](gitlab-tools/) | Choosing the GitLab MCP tools of a workspace |
| [`ai-model-service`](ai-model-service/) | Running the agent through the AI model service |
| [`mcp-readonly`](mcp-readonly/README.md) | Read-only GitLab and Kubernetes MCP through the relay, with the token from `mcp_tokens` |
