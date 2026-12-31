---
title: LiteLLM walkthrough
weight: 75
description: One workspace on your own LiteLLM, with a model call and an MCP tool call from inside the sandbox. Output from a clean Ubuntu 24.04 VM.
---

LiteLLM is optional: without it, zero uses your GitHub Copilot login instead ([Model providers](../providers/)). This walkthrough is for a setup that uses its own LiteLLM.

**Outcome:** one workspace runs its model calls and one MCP tool through your LiteLLM, and `zero rm` deletes the sandbox's model key. This page shows the real output of each step.

Run `zero install` first ([Install](../install/)).

## 1. Point zero at LiteLLM and sign in

```sh
zero config set --global litellm https://litellm.localhost
zero auth login litellm --endpoint https://litellm.localhost --insecure-storage
```

```text
changed litellm (personal, /home/tester/.local/state/zero/local.yaml; never in the team config)
open this address to sign in:
https://litellm.localhost/authorize?client_id=...
signed in to https://litellm.localhost
warning: the sign-in is kept in plain text (0600); zero doctor reports it
```

`--insecure-storage` keeps the token in a 0600 file. Without it, zero keeps the token in the OS keyring, which needs a running secret service (GNOME Keyring or KWallet). The keyring path is not yet proven on a VM; see the test sheet.

## 2. The team config

`~/.config/zero/config.yaml` (team config, the workspace and its models):

```yaml
workspaces:
  app:
    directories: [/tmp/app]
    models: [economy]
    model: economy
    policy:
      network:
        allow: [litellm.localhost]
      mcp_servers:
        - name: kube-readonly
          url: https://litellm.localhost/mcp/standin
          token_env: KUBE_TOKEN
          tools: [get_project]
```

```sh
zero config check
```

```text
config ok
```

`models:` needs `litellm` set (step 1). The names are exact, as LiteLLM lists them; there are no wildcards. Leave `models:` out to get every model your sign-in lists.

**MCP names.** The `name:` is zero's name for the server. It must be lowercase `a-z`, `0-9` and `-` (no `_`, not at the start or end). The `url:` is LiteLLM's route, and its last path segment (`standin` here) is LiteLLM's alias. zero's name and the alias may differ: this guide uses `kube-readonly` for zero and `standin` for LiteLLM.

## 3. Start the sandbox

```sh
zero -w app up --approve
```

```text
models: 1 through the model proxy (economy)
z-ddf26fca75de ready: http://127.0.0.1:43803 dir /tmp/zero/app
no GitLab folder in this workspace: the agent has no push access here (zero pushes to GitLab only)
next: zero opencode -w app
```

`--approve` accepts the policy change that `mcp_servers` and `network.allow` add. Without a terminal, `up` refuses until you pass it.

## 4. Model call from inside the sandbox

The gate key is in `~/.local/state/zero/<sandbox>/gate.key`; replace `<gate key>` below with it.

The sandbox calls zero's model relay, which forwards to LiteLLM with the sandbox's own key:

```sh
openshell sandbox exec --name z-ddf26fca75de -- sh -c 'curl -s -H "Authorization: Bearer $LLM_API_KEY" http://host.openshell.internal:18098/s/<gate key>/llm/v1/chat/completions -d "{\"model\":\"economy\",\"messages\":[{\"role\":\"user\",\"content\":\"answer with the single word: pong\"}]}"'
```

```text
{"id":"standin-1","model":"github_copilot/claude-haiku-4.5","object":"chat.completion","choices":[{"finish_reason":"stop","index":0,"message":{"content":"pong","role":"assistant"}}]}
```

The agent's own call, `zero -w app run "..."`, is not shown above: this section shows only the relay call, from the sandbox shell, with the output above. The agent call against LiteLLM v1.115.0 with `models:` unset (all models) is the one not recorded here; check it with `zero -w app run "..."` before relying on it.

## 5. MCP tool call from inside the sandbox

```sh
zero config set --global mcp_tokens.kube-readonly "cat /path/to/token"
```

The server's token comes from `mcp_tokens` in your local file, not the team config. The command runs per request.

```sh
openshell sandbox exec --name z-ddf26fca75de -- sh -c 'curl -s -H "content-type: application/json" -H "accept: application/json, text/event-stream" http://host.openshell.internal:18097/s/<gate key>/mcp/kube-readonly -d "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/call\",\"params\":{\"name\":\"get_project\",\"arguments\":{\"id\":\"42\"}}}"'
```

```text
{"jsonrpc":"2.0","id":2,"result":{"content":[{"text":"project 42: zero-standin-ok","type":"text"}],"isError":false}}
```

## 6. Delete the sandbox

```sh
zero -w app rm -y
```

```text
removed sandbox z-ddf26fca75de
workspace app is kept; to delete it: zero -w app workspace rm
```

zero deletes the sandbox's model key at LiteLLM. Calling LiteLLM with that key afterwards returns `401`.

## 7. Uninstall

```sh
echo yes | sudo zero uninstall
```

```text
zero uninstall: done
```

Your workspaces, team config and state stay. `zero uninstall --purge` removes them.
