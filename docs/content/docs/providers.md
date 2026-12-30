---
title: Model providers
weight: 70
description: Where the model login lives for opencode, Copilot CLI and Claude Code, without and with the AI model service.
---

A tool in the sandbox needs a model. zero offers two setups. In both, the sandbox never holds a readable provider credential. It holds a placeholder, and the real value is added outside the sandbox, on the way to the one host it belongs to.

## The two setups

| | Without the AI model service (default) | With the AI model service |
|---|---|---|
| Set in | nothing | `litellm` (in your local config, `zero config set --global litellm URL`), `providers`, `models` in `~/.config/zero/config.yaml` |
| You log in | on the host: `opencode auth login`, GitHub Copilot | once, in the service's UI: connect GitHub Copilot |
| The sandbox holds | a placeholder for the Copilot sign-in | a placeholder for its own service key |
| Model hosts the sandbox reaches | `api.githubcopilot.com`, `opencode.ai`, `models.opencode.ai` | none. Only the service on your machine, and of it only the model list and the model calls (chat, responses, messages, token count, embeddings) |
| `zero opencode`, `zero opencode --web` | yes | yes |
| `zero run` | yes | yes, with `model:` in zero's config, or `model: llm/github_copilot/...` in the repository's `opencode.json`. opencode's own default model is not reachable here |
| Copilot inside `zero vscode` | yes | no: it has no login and no way out |
| `zero copilot` | yes | yes, with `--model` or `model:` for the workspace |
| `zero claude` | no | yes, with `--model` or `model:` for the workspace |
| Needs | the host's opencode with a Copilot login | Docker or podman (with compose) for the AI model service |

`zero doctor` reports what is missing:

- Without the service: `model sign-in`.
- With the service: `AI model service: container tool` and `AI model service: sign-in`.

When every workspace uses the service, `model sign-in` shows `na`, because no opencode sign-in on this computer is needed.

## Without the AI model service

Log in once on the host:

```
opencode auth login
```

Choose GitHub Copilot. `zero up` takes that login when it creates a sandbox. A sandbox created before the login has none: run `zero rm`, then `zero up`.

- **opencode** starts with its own default model, a free one with a daily limit. `/models` lists the models, including the Copilot ones. Or set `model` in an `opencode.json` of the repository.
- **Copilot CLI** uses the same login:

  ```
  $ zero -w app copilot -p "answer with the single word: pong"
  copilot: /usr/local/bin/copilot may reach api.githubcopilot.com
  pong
  ```

  The output is shortened: the CLI also prints usage figures. The first line appears once, when zero opens that host for the program. The CLI's built-in GitHub tools do not connect, because `api.github.com` stays closed to it.
- **Claude Code** is not offered in this setup. It would need an Anthropic login, and zero brings none.

## With the AI model service

The AI model service is a LiteLLM you run (or a provider runs) yourself, named by its URL. zero does not run one. The sandbox reaches models only through it. The switch, and what `zero up` prints, are in [Policy: Models through the AI model service](../policy/#models-through-the-ai-model-service).

Set the URL in your personal `local.yaml` and sign in on this computer:

```sh
zero config set --global litellm https://llm.example.com
zero auth login litellm --endpoint https://llm.example.com
```

The sign-in uses your browser (PKCE) and is kept in the OS keyring, which needs a secret service on the login session (GNOME Keyring, KWallet). Without one, `--insecure-storage` keeps it in a 0600 file; `zero doctor` warns about that file. A token file (`--token-file`) can be used instead; zero never gives it to a sandbox. `zero auth login` with no service name is GitLab; `zero auth login litellm` is the LiteLLM sign-in.

Each sandbox gets its own key from the service, limited to the models its workspace lists and to 7 days. zero deletes the key when the sandbox or its workspace is removed. A sandbox cannot mint keys or call the service's management routes.

All three tools then use the models the workspace lists. Copilot CLI and Claude Code need the model named on each call:

```
$ zero -w app copilot --model github_copilot/claude-haiku-4.5 -p "what is 30 plus 12? answer with the number only"
42
$ zero -w app claude --model github_copilot/claude-haiku-4.5 -p "what is 17 plus 25? answer with the number only"
42
```

In opencode the models appear as `llm/github_copilot/...` in `/models`.

The team's `config.yaml` lists a workspace's models; the URL stays in your `local.yaml`. A team file that names `litellm` is refused.

`providers:` needs no `provider_keys` entry when `litellm` is set: the service holds the provider keys. Without `litellm`, each key provider (`openai`, `anthropic`, `openrouter`) needs its `provider_keys.<provider>` command.

## Limits and open points

- **The service sees everything.** It sees every prompt and answer, and it holds your Copilot connection. Two LiteLLM releases were compromised in 2026 (March and October). zero pins the service's image by digest ([ADR 0049](https://github.com/Breee/z3r0/blob/main/docs/adr/0049-zero-cp-is-the-one-front-door-one-config-file.md)).
- **Claude Code.** Anthropic supports Claude Code behind a gateway with Claude models only. Shown here: a Claude model served by Copilot. No other model was tried ([ADR 0052](https://github.com/Breee/z3r0/blob/main/docs/adr/0052-claude-code-runs-in-the-sandbox-through-the-model-proxy.md)).
- **Providers.** GitHub Copilot is always available. With a key you can add `openai`, `anthropic` and `openrouter` through `provider_keys` ([Policy](../policy/#models-through-the-ai-model-service), ADR 0056). Only `openrouter` was run with a real key; `openai` and `anthropic` were not. Anyone who may use Docker on this machine can read the key with `docker inspect`.
- **External LiteLLM.** Checked against LiteLLM 1.115.0 (PoC 58): non-admin key minting, `key_type: llm_api` refusing `/key/*` and `/user/*`, single-use refresh tokens. The live sandbox proof is pending.
- **Former bundled service (removed, ADR 0105).** It was tested with zero's pinned image (PoC 46). A sandbox-style key listed and called `mine/<id>`, and the endpoint key appeared in no answer. Not run: an HTTPS endpoint, and opencode in a sandbox with such a model. A model added at the endpoint appears after the next start of the service.
- **Model names.** zero checks a workspace's `model:` against its list, not whether the provider serves it. A model the provider refuses shows as the provider's error (ADR 0054).
- **Not run for this page.** The screens of `zero copilot` and `zero claude` in a terminal, `zero run` with a model set in the repository, and VS Code with the AI model service.
- **Scope.** Instructions and skills of a workspace are given to opencode only.
- **Host configuration.** The personal opencode configuration of the host (plugins, MCP servers, other providers) is not carried into the sandbox ([#153](https://github.com/Breee/z3r0/issues/153)).

## Tools without the model proxy

A workspace's MCP tools come from a tool provider (ADR 0084). With the model proxy on, the tools go through the proxy's MCP entry. Without it, the workspace gets exactly the tools it lists, and no server is started for tools it does not list. The tool credential stays outside the sandbox; the sandbox only sees the server name and URL.

Status: the grant model is built; the agentgateway identity without SPIRE is not proven yet (issue #178, PoC open). Attack paths P40 and P41 in [Attack paths](../../attack-paths) track this.
