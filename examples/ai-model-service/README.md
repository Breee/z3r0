# AI model service

In `~/.config/zero/config.yaml`:

```yaml
parts:
  models: litellm
workspaces:
  app:
    models: [github_copilot/*]
    model: github_copilot/claude-haiku-4.5
```

`zero up` starts the service on your machine. Connect your Copilot account to it once (see the [policy page](../../docs/content/docs/policy.md#models-through-the-ai-model-service)).
