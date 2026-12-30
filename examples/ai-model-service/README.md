# AI model through your LiteLLM

zero runs no model service of its own. Point it at your external LiteLLM
(ADR 0105). In `~/.config/zero/local.yaml` (your own file, never the team config):

```yaml
litellm: https://llm.example.com
```

Sign in once, then zero mints one key per sandbox at that LiteLLM:

```sh
zero auth login litellm --endpoint https://llm.example.com
```

In the team `config.yaml`, a workspace lists the models it may use:

```yaml
workspaces:
  app:
    models: [github_copilot/*]
    model: github_copilot/claude-haiku-4.5
```

Connect your Copilot account in the LiteLLM's own web page, once. `zero doctor`
shows the sign-in state.
