---
title: "Optional: models through LiteLLM"
description: "Run one workspace's models through your own LiteLLM. LiteLLM is optional."
---

# Optional: models through LiteLLM

LiteLLM is optional. Without it, zero uses the GitHub Copilot login of the host's opencode. This example is for a setup that wants the models of its own LiteLLM.

Copy [`config.yaml`](config.yaml) into `~/.config/zero/config.yaml` under `workspaces:`. It lists the exact model names of one workspace:

```yaml
workspaces:
  app:
    directories: [~/src/app]
    models: [economy, ollama/llama3.2:3b]
    model: economy
```

- `models:` are names as your LiteLLM lists them. No wildcards; `ollama/*` is refused.
- Without a `models:` key, the workspace gets every model the proxy lists for your sign-in. `models: []` gets none.
- `model:` must be one of `models:`. Without it, zero names the first model the proxy lists and prints which one.

Point zero at your LiteLLM. Set the URL in your own file (`~/.local/state/zero/local.yaml`, not the team config) and sign in once:

```sh
zero config set --global litellm https://YOUR-LITELLM
zero auth login litellm --endpoint https://YOUR-LITELLM
```

Then check: `zero config check` and `zero doctor`.

Full rules: [Model providers](../../docs/content/docs/providers.md) and [Policy](../../docs/content/docs/policy.md#models-through-litellm-optional).
