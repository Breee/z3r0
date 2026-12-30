---
title: "External LiteLLM"
description: "Run the agent's models through your own LiteLLM instead of the host's Copilot login."
---

# External LiteLLM

Copy [`config.yaml`](config.yaml) into `~/.config/zero/config.yaml` under `workspaces:`. It lists the models of one workspace and the default model:

```yaml
providers: [github_copilot]
workspaces:
  app:
    directories: [~/src/app]
    models: [github_copilot/*]
    model: github_copilot/claude-haiku-4.5
```

`providers:` names the providers the models come from. `models:` names them per workspace: `PROVIDER/MODEL`, or `PROVIDER/*` for every model of a listed provider. `model:` must be one of `models:`.

Point zero at your LiteLLM. Set the URL in your own file (`~/.local/state/zero/local.yaml`, not the team config) and sign in once:

```sh
zero config set --global litellm https://YOUR-LITELLM
zero auth login litellm --endpoint https://YOUR-LITELLM
```

Then check: `zero config check` and `zero doctor`. The `AI model service: sign-in` check must pass.

The provider keys stay in LiteLLM. `providers:` needs no `provider_keys` entry when `litellm` is set.

Full rules: [Providers](../../docs/content/docs/providers.md) and [Policy](../../docs/content/docs/policy.md#models-through-the-ai-model-service).
