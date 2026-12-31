---
title: Model providers
weight: 70
description: "Where the model login lives: your GitHub Copilot login (default) or an optional LiteLLM."
---

The sandbox's tools need a model. Two setups exist. Both keep the real provider credential outside the sandbox: the sandbox holds a placeholder, and the real value is added on the way to its one host.

| | GitHub Copilot (default) | LiteLLM (optional) |
|---|---|---|
| Set up with | `opencode auth login` on this computer | `zero config set --global litellm URL`, then `zero auth login litellm --endpoint URL` |
| Models | the Copilot models of your login | the models your LiteLLM lists for you |
| Sandbox reaches | `api.githubcopilot.com`, `opencode.ai`, `models.opencode.ai` | only your LiteLLM's model list and model calls |
| `zero opencode`, `zero run` | yes | yes |
| `zero copilot` | yes | yes, with `--model` |
| `zero claude` | no | yes, with `--model` |
| Copilot in `zero vscode` | yes | no |

`zero doctor` reports the missing one: `model sign-in` for Copilot, `AI model service: sign-in` for LiteLLM.

## GitHub Copilot (default)

```sh
opencode auth login
```

Choose GitHub Copilot. `zero up` takes this login when it creates a sandbox. A sandbox created before you signed in has none: run `zero rm`, then `zero up`.

- opencode starts with its default model. `/models` lists the others, including the Copilot ones. Or set `model` in the repository's `opencode.json`.
- Copilot CLI uses the same login:

  ```
  zero -w app copilot -p "answer with the single word: pong"
  ```

- Claude Code is not offered in this setup, because it needs an Anthropic login.

## LiteLLM (optional)

LiteLLM is a proxy you run, or a provider runs, named by its URL. zero runs none. Sign in on this computer:

```sh
zero config set --global litellm https://llm.example.com
zero auth login litellm --endpoint https://llm.example.com
```

The sign-in uses your browser and is kept in the OS keyring. Without a secret service, add `--insecure-storage` to keep it in a 0600 file. `zero doctor` warns about that file.

Skills from the same LiteLLM are pulled with `zero skills pull litellm --endpoint https://llm.example.com` (see [Policy](../policy/#instructions-and-skills)). The sign-in is the one above; no key is used.

The models per workspace are in [Policy](../policy/#models-through-litellm-optional). Copilot CLI and Claude Code need the model named on each call:

```
zero -w app copilot --model economy -p "what is 30 plus 12? answer with the number only"
zero -w app claude --model economy -p "what is 17 plus 25? answer with the number only"
```

The provider keys stay in the LiteLLM. The LiteLLM keeps its own provider logins (for example a Copilot account) on its web page.

The URL lives in your local file and never in the team config.

## Limits

- **The service sees everything.** It sees every prompt and answer, and it holds your Copilot connection. Run it yourself or trust its operator.
- **Claude Code** works with Claude models through a gateway. Only a Claude model served by Copilot was tested.
- **Model names** are checked against the workspace's `models:` list, not against the LiteLLM. A name the LiteLLM refuses shows as the LiteLLM's error.
- **Plain http.** A LiteLLM URL must be https. `http://` needs `allow_http: true` in the endpoint's config, and the key then crosses the network readable.
- **Host configuration.** Your personal opencode setup (plugins, MCP servers, other providers) is not copied into the sandbox.
