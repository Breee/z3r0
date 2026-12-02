---
title: Model providers
weight: 4
description: Where the model login lives for opencode, Copilot CLI and Claude Code, without and with the AI model service.
---

A tool in the sandbox needs a model. There are two setups. In both, no provider credential is readable inside the sandbox: the sandbox holds a placeholder, and the real value is put in outside, on the way to the one host it belongs to.

| | Without the AI model service (default) | With the AI model service |
|---|---|---|
| Set in | nothing | `parts.models`, `providers`, `models` in `~/.config/zero/config.yaml` |
| You log in | on the host: `opencode auth login`, GitHub Copilot | once in the service's UI: connect GitHub Copilot |
| The sandbox holds | a placeholder for the Copilot sign-in | a placeholder for its own service key |
| Model hosts the sandbox reaches | `api.githubcopilot.com`, `opencode.ai`, `models.opencode.ai` | none; only the service on your machine, and of it only the model list and the model calls (chat, responses, messages, token count, embeddings) |
| `zero opencode`, `zero web` | yes | yes |
| `zero run` | yes | with `model:` for the workspace in zero's config, or `model: litellm/github_copilot/...` in the repository's `opencode.json`; opencode's own default model is not reachable here |
| Copilot inside `zero vscode` | yes | no: it has no login and no way out |
| `zero copilot` | yes | yes, with `--model` or `model:` for the workspace |
| `zero claude` | no | yes, with `--model` or `model:` for the workspace |
| Needs | the host's opencode with a Copilot login | Docker for the AI model service |

`zero doctor` says what is missing: `model sign-in` for the first setup, `AI model service: container tool` and `AI model service: sign-in` for the second. When every workspace uses the AI model service, `model sign-in` is `na`: no sign-in of opencode on this computer is needed then.

## Without the AI model service

Log in once on the host:

```
opencode auth login
```

Choose GitHub Copilot. `zero up` takes that login when it creates the sandbox; a sandbox created before the login has none (`zero rm`, then `zero up`).

**opencode** starts with its own default, a free model with a daily limit. `/models` lists the models, the Copilot ones among them; or set `model` in an `opencode.json` of the repository.

**Copilot CLI** uses the same login:

```
$ zero -c app copilot -p "answer with the single word: pong"
copilot: /usr/local/bin/copilot may reach api.githubcopilot.com
pong
```

The output is shortened: the CLI also prints its usage figures. The first line appears once, when zero opens that host for the program. The CLI's built-in GitHub tools do not connect: `api.github.com` stays closed for it.

**Claude Code** is not offered in this setup. It would need an Anthropic login, and zero brings none in.

## With the AI model service

zero starts a LiteLLM service on your machine and the sandbox reaches models only through it. How to switch it on, and what `zero up` prints, is in [Policy: Models through the AI model service](../policy/#models-through-the-ai-model-service).

All three tools then use the models the workspace lists. Copilot CLI and Claude Code need the model named each time:

```
$ zero -c app copilot --model github_copilot/claude-haiku-4.5 -p "what is 30 plus 12? answer with the number only"
42
$ zero -c app claude --model github_copilot/claude-haiku-4.5 -p "what is 17 plus 25? answer with the number only"
42
```

In opencode the models appear as `litellm/github_copilot/...` in `/models`.

### Your own LiteLLM

A LiteLLM you run yourself (on the LAN or the internet) can stand behind the AI model service ([ADR 0072](https://github.com/Breee/z3r0/blob/main/docs/adr/0072-own-litellm-endpoint-behind-the-model-proxy.md)). In `~/.config/zero/config.yaml`:

```yaml
parts: {models: litellm}
endpoints:
  - name: mine
    base_url: https://llm.example.org
provider_keys:
  mine: pass show my-litellm-key
workspaces:
  developer:
    models: ["mine/*"]
```

At the start of the service zero asks `<base_url>/v1/models` with the key and adds each model as `mine/<id>`; the key goes only into the service's environment. `zero doctor` checks that the endpoint answers with the key. `http://` is refused unless the entry says `allow_http: true`; `localhost` and `127.0.0.1` are refused, since the service runs in a container.

## Limits

- The AI model service sees every prompt and every answer and holds your Copilot connection. Two LiteLLM releases were compromised in 2026 (March and October). zero pins the service's image by digest ([ADR 0049](https://github.com/Breee/z3r0/blob/main/docs/adr/0049-zero-cp-is-the-one-front-door-one-config-file.md)).
- The service runs under Docker, a daemon with root rights, until the podman on the host can run health checks ([ADR 0051](https://github.com/Breee/z3r0/blob/main/docs/adr/0051-opt-in-parts-run-under-docker-until-podman-has-health-checks.md)).
- Anthropic supports Claude Code behind a gateway with Claude models only. Shown here: a Claude model served by Copilot. Another model was not tried ([ADR 0052](https://github.com/Breee/z3r0/blob/main/docs/adr/0052-claude-code-runs-in-the-sandbox-through-the-model-proxy.md)).
- Providers are GitHub Copilot, and with a key `openai`, `anthropic`, `openrouter` (`provider_keys`, see [Policy](../policy/#models-through-the-ai-model-service), ADR 0056). Run with a real key: `openrouter` only; `openai` and `anthropic` were not run. The key is readable with `docker inspect` by everyone who may use Docker on this machine.
- Own LiteLLM: run with zero's pinned service image against a second LiteLLM with one test model over plain HTTP on the Docker bridge address (PoC 46): a sandbox-style key listed and called `mine/<id>`, the endpoint key was in no answer. Not run: an HTTPS endpoint, opencode in a sandbox with such a model. A model added at the endpoint appears after the next start of the service.
- zero checks a workspace's `model:` against its list, not whether the provider serves it; a model the provider refuses shows as the provider's error (ADR 0054).
- Run for this page: the three quoted commands, `zero up`, `zero doctor`, and opencode with a `litellm/` model inside the sandbox. Not run: the screens of `zero copilot` and `zero claude` in a terminal, `zero run` with a model set in the repository, VS Code with the AI model service.
- Instructions and skills of a workspace are told to opencode only.
- The personal opencode configuration of the host (plugins, MCP servers, other providers) is not carried into the sandbox ([#153](https://github.com/Breee/z3r0/issues/153)).
