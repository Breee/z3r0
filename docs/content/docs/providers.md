---
title: Model providers
weight: 70
description: "Where the model login lives for opencode, Copilot CLI and Claude Code: with the GitHub Copilot login (default) or with an optional LiteLLM."
---

A tool in the sandbox needs a model. zero offers two setups, and LiteLLM is optional: you do not need it. Without it, the sandbox uses the GitHub Copilot login on your computer. With it, the sandbox uses the models of a LiteLLM you name. In both, the sandbox never holds a readable provider credential. It holds a placeholder, and the real value is added outside the sandbox, on the way to the one host it belongs to.

## The two setups

| | Without LiteLLM (default) | With LiteLLM (optional) |
|---|---|---|
| Set in | nothing | `litellm` (in your local config, `zero config set --global litellm URL`), and `models` per workspace in the team config |
| You log in | on the host: `opencode auth login`, GitHub Copilot | on this computer: `zero auth login litellm`; the LiteLLM holds its own provider logins |
| The sandbox holds | a placeholder for the Copilot sign-in | a placeholder for the Copilot sign-in, and a placeholder for its own LiteLLM key (one per workspace) |
| Model hosts the sandbox reaches | `api.githubcopilot.com`, `opencode.ai`, `models.opencode.ai` | `api.githubcopilot.com` for the Copilot login, and your LiteLLM URL: of it only the model list and the model calls (chat, responses, messages, token count, embeddings). No `opencode.ai` |
| `zero opencode`, `zero opencode --web` | yes | yes, Copilot and LiteLLM models together |
| `zero run` | yes | yes. With no `model:`, zero names the first model the LiteLLM lists (printed at `zero up`) |
| Copilot inside `zero vscode` | yes | no: it has no Copilot login and no way out |
| `zero copilot` | yes | yes, with `--model` for the model name the LiteLLM lists |
| `zero claude` | no | yes, with `--model` for the model name the LiteLLM lists |
| Needs | the host's opencode with a Copilot login | a LiteLLM you run or a provider runs, and a sign-in to it; a Copilot login on the host is optional |

`zero doctor` reports what is missing:

- Without LiteLLM: `model sign-in`.
- With LiteLLM: `AI model service: sign-in` (and the reachability of the URL).

When every workspace uses LiteLLM, `model sign-in` shows `na`, because no opencode sign-in on this computer is needed.

## Without LiteLLM (the default)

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

  This output is from a run with a real Copilot login. A setup that was only started without a login is not shown here.
- **Claude Code** is not offered in this setup. It would need an Anthropic login, and zero brings none.

## With LiteLLM (optional)

LiteLLM is a proxy you run, or a provider runs, named by its URL. zero does not run one. Use it if you want the models of that proxy instead of the Copilot login. The rules, and what `zero up` prints, are in [Policy: Models through LiteLLM](../policy/#models-through-litellm-optional).

Set the URL in your personal `local.yaml` and sign in on this computer:

```sh
zero config set --global litellm https://llm.example.com
zero auth login litellm --endpoint https://llm.example.com
```

The sign-in uses your browser (PKCE) and is kept in the OS keyring, which needs a secret service on the login session (GNOME Keyring, KWallet). Without one, `--insecure-storage` keeps it in a 0600 file; `zero doctor` warns about that file. A token file (`--token-file`) can be used instead; zero never gives it to a sandbox. `zero auth login` with no service name is GitLab; `zero auth login litellm` is the LiteLLM sign-in.

Skills from the same LiteLLM are pulled with `zero skills pull litellm --endpoint https://llm.example.com` (see [Policy](../policy/#instructions-and-skills)). The sign-in is the one above; no key is used.

Each sandbox gets its own key from the proxy, limited to the models its workspace lists and to 7 days. zero deletes the key when the sandbox or its workspace is removed. A sandbox cannot mint keys or call the proxy's management routes.

**Which models.** Names are exact, as the LiteLLM lists them: `economy`, `ollama/llama3.2:3b`. There are no wildcards.

- A workspace with no `models:` key gets every model the proxy lists for your sign-in. `zero up` resolves that list into the names the key gets, and prints how many models and that it is all of them.
- `models: [a, b]` gets exactly those names.
- `models: []` gets no models.
- With no `model:` key, zero names the first model the proxy lists, and prints which one.

All three tools then use the models the workspace lists. Copilot CLI and Claude Code need the model named on each call:

```
$ zero -w app copilot --model economy -p "what is 30 plus 12? answer with the number only"
$ zero -w app claude --model economy -p "what is 17 plus 25? answer with the number only"
```

The team's `config.yaml` lists a workspace's models; the URL stays in your `local.yaml`. A team file that names `litellm` is refused.

The provider keys stay in the LiteLLM. zero has no provider list and no `provider_keys` setting.

## Limits and open points

- **The service sees everything.** It sees every prompt and answer, and it holds your Copilot connection. Two LiteLLM releases were compromised in 2026 (March and October). zero pins the service's image by digest ([ADR 0049](https://github.com/Breee/z3r0/blob/main/docs/adr/0049-zero-cp-is-the-one-front-door-one-config-file.md)).
- **Claude Code.** Anthropic supports Claude Code behind a gateway with Claude models only. Shown here: a Claude model served by Copilot. No other model was tried ([ADR 0052](https://github.com/Breee/z3r0/blob/main/docs/adr/0052-claude-code-runs-in-the-sandbox-through-the-model-proxy.md)).
- **Providers.** Without LiteLLM, the models are those of the host's Copilot login. With LiteLLM, the models are those the LiteLLM lists; zero reads no provider from a name. The `provider_keys` setting is gone (ADR 0105): a provider's key belongs in the LiteLLM.
- **External LiteLLM.** Checked against LiteLLM 1.115.0 (PoC 58): non-admin key minting, `key_type: llm_api` refusing `/key/*` and `/user/*`, single-use refresh tokens. The live sandbox proof is in [walkthrough](../litellm-walkthrough/).
- **Model names.** zero checks a workspace's `model:` against its `models:` list, not whether the LiteLLM serves it. A model the LiteLLM refuses shows as the LiteLLM's error (ADR 0054).
- **Not run for this page.** The screens of `zero copilot` and `zero claude` in a terminal, and VS Code without a Copilot login.
- **Scope.** Instructions and skills of a workspace are given to opencode only.
- **Host configuration.** The personal opencode configuration of the host (plugins, MCP servers, other providers) is not carried into the sandbox ([#153](https://github.com/Breee/z3r0/issues/153)).

## Tools without the model proxy

A workspace's MCP tools come from a tool provider (ADR 0084). With the model proxy on, the tools go through the proxy's MCP entry. Without it, the workspace gets exactly the tools it lists, and no server is started for tools it does not list. The tool credential stays outside the sandbox; the sandbox only sees the server name and URL.

Status: the grant model is built; the agentgateway identity without SPIRE is not proven yet (issue #178, PoC open). Attack paths P40 and P41 in [Attack paths](../../attack-paths) track this.
