---
title: Policy
weight: 50
description: "What a workspace may reach and do: hosts, capabilities, GitLab tools, instructions, skills and models."
---

A workspace's policy decides which hosts the sandbox reaches and what the agent may do with GitLab. You set it in your config, on your machine. The sandbox cannot read or change it. A repository's own `.zero/policy.yaml` is not read: `zero up` refuses to start while one is present and names the setting to move.

A change applies at the next `zero up`, also on a running sandbox.

## Policy block

```yaml {filename="~/.config/zero/config.yaml"}
workspaces:
  app:
    directories: [...]
    policy:
      network:
        allow:
          - proxy.golang.org
          - sum.golang.org
      capabilities:
        - git.read
        - git.commit
        - git.push
        - gitlab.issue.read
        - gitlab.mr.read
        - gitlab.pipeline.read
      tools: [default]
```

Without a `policy:` block, a workspace gets the default capabilities below and no extra host and no tools.

## Capabilities

| Capability | Default | What the agent can do |
|---|---|---|
| `git.read` | on | read and clone the workspace's projects |
| `git.commit` | on | commit in the sandbox |
| `git.push` | on | push to `zero/<topic>` branches through the push gate |
| `gitlab.issue.read` | on | read issues |
| `gitlab.mr.read` | on | read merge requests |
| `gitlab.pipeline.read` | on | read pipelines and jobs |
| `ci.run` | off | a push may start a pipeline |
| `gitlab.mr.create` | off | open merge requests. Needs `ci.run` |

An unknown capability stops `zero up`.

**GitLab.** The sandbox reaches the GitLab host for the projects of its workspace only. Other projects, the user and group API, GraphQL, MCP and snippets are refused.

**Hosts.** `network.allow` opens HTTPS (port 443) to each host, read-only. Everything else is blocked. The model endpoint is always reachable.

### ci.run

Without `ci.run`, every push gets `ci.skip`, so no pipeline runs agent code on your runners. With `ci.run`, a push starts the pipeline, except while the branch changes the pipeline definition (`.gitlab-ci.yml`, `.gitlab/`, any `.yml` or `.yaml`). Then the pipeline is skipped and the push output says so. `ci.run` also lets the access read the whole project through the API.

### gitlab.mr.create

A merge request starts a merge request pipeline, which GitLab does not let zero skip. So zero refuses `gitlab.mr.create` without `ci.run`. With the default policy you open the merge request yourself.

## Approval of wider policy

When a change allows more (a new host, capability, tool, MCP server or sandbox image), `zero up` prints what is new and asks:

```
policy widens for zero-app:
  network example.com
  tool create_merge_request
  image (dev image) -> ghcr.io/acme/sandbox:1
approve? [y/N]
```

- `zero up --approve` answers yes.
- Without a terminal and without `--approve`, `zero up` refuses.
- A narrower policy applies without a question.
- A new workspace gets a first-run question that shows the policy it will write.

## GitLab tools

`policy.tools` lists the GitLab MCP tools the agent may use. `default` stands for 15 read tools: projects, files, branches, tags, commits, merge requests, pipelines, jobs, work items and labels. You can also name tools one by one:

```yaml {filename="~/.config/zero/config.yaml"}
workspaces:
  small:
    directories: [...]
    policy:
      tools: [get_project, list_branches]
```

An unknown tool name stops every zero command until you fix it. A top-level `tools:` key is refused: move it into `policy:`.

Tools reach the agent through the model proxy, so they need LiteLLM ([Providers](../providers/)). Without LiteLLM the list only sets what the GitLab access may do. Tool calls are not logged one by one, and the access is renewed while `zero-cp` runs and the sandbox is up (`zero up` renews it too).

## MCP servers

- zero makes a second GitLab access for the workspace's projects, limited to what the listed tools need. It stays on the host; the sandbox never holds it.
- The sandbox's own access gets no tool permissions.
- opencode in the sandbox sees one MCP server, `gitlab`, with the listed tools and no others. Tool names start with `gitlab_<workspace>-`.
- `zero workspace inspect NAME` shows the list. `zero down` and `zero rm` revoke the access.

Limits:

- A new or changed list restarts the AI model service at `zero up`. Every sandbox that uses it waits about 20 seconds.
- The model-proxy tool access lasts two days and is renewed only at `zero up`. The forge tools of the relay (below) are renewed while the sandbox runs.
- Tool calls are not recorded one by one. Only opencode is told about the server.

{{< callout type="warning" >}}
Without LiteLLM, the list above only decides what the access may do. The model-proxy path cannot serve the tools then. Servers granted under `mcp_servers` (below) work without LiteLLM.
{{< /callout >}}

## MCP servers through the relay

A server outside the model proxy is granted in the workspace policy. The sandbox calls zero's relay on the host; the relay holds the upstream token, so the sandbox never sees it.

The grant is in the workspace's `policy:` block in `~/.config/zero/config.yaml`, under `workspaces.<name>`:

```yaml {filename="~/.config/zero/config.yaml"}
workspaces:
  app:
    directories: [...]
    policy:
      mcp_servers:
        - name: kube-readonly
          url: http://127.0.0.1:18093/mcp
          token_env: KUBE_TOKEN       # host environment variable; required
          tools:
            - pods_list_in_namespace
            - pods_get
```

- The URL is `https`, or `http` to `127.0.0.1` or `localhost`.
- The token command goes in your local file, `~/.local/state/zero/local.yaml`, under `mcp_tokens`. Set it with `zero config set --global mcp_tokens.kube-readonly COMMAND`. It runs per request, without a shell, and is never printed. Without it, zero reads `token_env` from the host.
- Only the granted tools are offered to opencode. Any other call returns HTTP 403.
- A new server or a wider tool list asks at `zero up`.

### The forge tools through the relay (ADR 0104)

The workspace's forge tools (`policy.tools`) also go through the relay, as one server named `forge`. You write no entry for it: zero adds it to the workspace policy from the tool list, and it goes through the same approval as any other server (a first grant or a new tool asks at `zero up`).

- zero mints a short-lived token for the forge tools, scoped to the workspace's project paths and the permissions the tools need. It is kept on the host, in the sandbox's state directory, mode 0600. The sandbox never gets it.
- The token is made at `zero up`. A running sandbox renews it before it ends (upkeep in `zero-cp`), with the tools it was made for. `zero pause` and `zero rm` revoke it on the forge.
- The name `forge` is reserved. A `mcp_servers` entry named `forge` in your config, a team config or a repo is refused with "name is reserved for the workspace's forge tools". Pick another name for your own server.
- The `forge` server never reads `token_env` or `mcp_tokens`: without the minted token it fails closed.
- A sandbox with no GitLab folder (an MCP-only workspace) works too: zero writes a gate-only network rule for the relay while a server is granted.

Checked live (kubernetes-mcp-server over TLS in a test environment; GitLab 19.7 test instance), from inside a real sandbox:

```
1 initialize via relay: HTTP/1.1 200 OK
2 tools/list: "pods_get", "pods_list_in_namespace"          (granted only)
3 granted pods_list_in_namespace: test pod found
4 pods_delete:       HTTP 403  tool not granted to this workspace
5 resources_get(Secret): HTTP 403  tool not granted to this workspace
6 gitlab (not granted server): HTTP 403
7 bad gate key: HTTP 403
8 LIVE-SECRET value in any answer: 0
9 token variables in sandbox environment: 0

GitLab MCP (gitlab-readonly, get_project only):
1 initialize via relay: HTTP/1.1 200 OK
2 tools/list: "get_project"                                   (granted only)
3 granted get_project: project found
4 save_work_item: HTTP 403  tool not granted to this workspace
5 delete_pipeline: HTTP 403  tool not granted to this workspace
6 glpat in sandbox environment: 0; issues created by refused writes: 0
```

Product limits seen on GitLab 19.7 (free plan): the MCP endpoint needs a fine-grained PAT with `execute_mcp_tool` plus `read_code`, `read_merge_request`, `read_project`. A token without the project permission for a write (`save_work_item` needs "Work Item: Create") is refused by GitLab itself, not by zero. Impersonation tokens cannot be created for the test user here ("Not permitted to create"), so the read-only PAT was minted for the admin test identity.

## Instructions and skills

Skills can also come from a LiteLLM Skills Hub. Sign in to LiteLLM first (`zero auth login litellm`), then pull the skills your sign-in may see:

```sh
zero skills pull litellm --endpoint https://llm.example.com
```

Each skill lands in `~/.local/state/zero/skills/litellm/<name>/`, with its `SKILL.md`. Naming that folder under `skills:` does NOT work today: `skills:` refuses any path outside the workspace's `directories:`, and this folder is outside them, so `zero up` stops with an error. This is open. zero does not run a skill's files; the agent only reads them, read-only in the sandbox. A skill is refused when its archive has a path that leaves its folder, a symlink, an absolute or backslash name, a file over 2 MiB, more than 16 MiB unpacked, more than 200 entries, or no `SKILL.md` at its root. A failed pull keeps the previous copy. Your sign-in is never given to a sandbox, and an LLM API key cannot read the hub (LiteLLM returns 403).

Instructions (text files) and skills (directories with a `SKILL.md`) are copied read-only into the sandbox, and opencode is told about them:

```yaml {filename="~/.config/zero/config.yaml"}
workspaces:
  team:
    directories: [...]
    instructions: [~/zero/instructions/review.md]
    skills: [~/zero/skills/go-review]
```

A changed or removed entry applies at the next `zero up`. A missing path, a skill without `SKILL.md`, or two entries with one name stops every zero command until you fix it.

- Only opencode is told about them. Other tools find the files under `/tmp/zero-input/.zero/`.
- A skill is offered to the model only if its `SKILL.md` has a `description`.
- They count toward `zero up --max-input`. They do not work with the MicroVM backend.
- zero does not touch a repository's own `opencode.json`. opencode combines both.

zero also writes its own file for the agent, `~/.config/zero/zero.md` in the sandbox. It says what the policy allows and how to handle a refused push.

## Models through LiteLLM (optional)

Without LiteLLM, the sandbox uses your GitHub Copilot login ([Providers](../providers/)). With LiteLLM, it uses the models of the LiteLLM you name. zero runs no LiteLLM of its own.

Set the URL in your local file, and the workspace's models in the team config:

```yaml
# ~/.config/zero/config.yaml
workspaces:
  app:
    directories: [...]
    models: [economy, ollama/llama3.2:3b]   # exact names, as your LiteLLM lists them
    model: economy                          # optional: the default model
```

```sh
zero config set --global litellm https://llm.example.com
zero auth login litellm --endpoint https://llm.example.com
```

| `models:` | Gets |
|---|---|
| no key | every model the proxy lists for your sign-in |
| `[a, b]` | exactly `a` and `b` |
| `[]` | no models |

- Names are exact. There are no wildcards: `ollama/*` is refused. `all-proxy-models`, `all-team-models` and `no-default-models` are refused too.
- `model:` must be one of the `models:`. Without it, zero names the first model the proxy lists and prints which.
- `zero up` makes one key for the sandbox at your LiteLLM. The key holds the workspace's models, lasts up to 7 days, and is renewed by `zero up` when less than 12 hours are left. `zero down` and `zero rm` delete it.
- The sandbox holds a placeholder for the key. The real key is added on the way to the proxy.
- `zero doctor` checks the LiteLLM sign-in.

Your LiteLLM's own config lists each model under `model_list`, with the provider in `litellm_params.model` (for example `openai/...` for an OpenAI-style endpoint). A model named `provider/model` in your `models:` list must match a `model_name` there. Its key is read from the environment, not written in the file:

```yaml
# LiteLLM's config, not zero's
model_list:
  - model_name: "acme/*"
    litellm_params:
      model: "openai/*"
      api_base: https://models.acme.example/v1
      api_key: os.environ/ACME_API_KEY
```

This is the form tested in PoC 28 (a stand-in provider; real providers are not run there). zero does not read or write this file.

## Next

- [Providers](../providers/): where the model login lives
- [Security](../security/): what the agent cannot do
