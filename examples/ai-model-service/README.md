---
title: "AI model service"
description: "Run the agent's models through the AI model service."
---

# AI model service

Copy [`config.yaml`](config.yaml) into `~/.config/zero/config.yaml`. It sets the service and one workspace's models:

```yaml
parts:
  models: llm
providers: [github_copilot]
workspaces:
  app:
    directories: [~/src/app]
    models: [github_copilot/*]
    model: github_copilot/claude-haiku-4.5
```

`zero up` starts the service on your machine. Connect your Copilot account to it once: see [Models through the AI model service](../../docs/content/docs/policy.md#models-through-the-ai-model-service).
