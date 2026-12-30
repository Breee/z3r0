---
title: Policy
weight: 50
description: "The rules of a workspace: hosts, capabilities, GitLab tools, instructions, skills and models."
---

A workspace has rules. They decide which hosts the sandbox can reach and what the agent's GitLab access may do. All of them live in one place: the workspace's `policy:` block in zero's configuration.

| Rule | Where it is set | Applies at |
|---|---|---|
| hosts, capabilities and GitLab tools | the workspace's `policy:` block | `zero up` |
| instructions and skills | zero's config | `zero up` |
| models (through LiteLLM, optional) | zero's config | `zero up` |

## Hosts, capabilities and tools

A workspace's policy is set in zero's configuration:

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

Without a `policy:` block, a workspace gets the capabilities above and no extra host and no tools.

**GitLab.** The sandbox can reach the GitLab host, but only the projects of its workspace. zero mints the agent's access for those projects only, and its egress rules refuse other projects, the user and group API, GraphQL, MCP and snippets. The agent cannot read the rest of gitlab.com.

**Model endpoint.** Always reachable.

Each entry under `network.allow` opens HTTPS (port 443) to that host, read-only. Everything else is blocked.

| Capability | Default | What the agent can do |
|---|---|---|
| `git.read` | on | read and clone the projects of the workspace |
| `git.commit` | on | commit in the sandbox |
| `git.push` | on | push to `zero/<topic>` branches of the workspace through the push gate |
| `gitlab.issue.read` | on | read issues |
| `gitlab.mr.read` | on | read merge requests |
| `gitlab.pipeline.read` | on | read pipelines and jobs |
| `ci.run` | off | pushes may start a pipeline |
| `gitlab.mr.create` | off | open merge requests; only together with `ci.run` |

An unknown key or capability stops `zero up`. zero never falls back to a wider policy.

### Who can change it

Only you change the policy, in zero's configuration on your machine. The sandbox cannot read or change it. A repository's own `.zero/policy.yaml` is not read: `zero up` refuses to start while one is present and names the setting to move.

### Changes take effect at `zero up`

A change applies at the next `zero up`, also on a running sandbox. A new host is reachable after you approve it. A removed host is refused from then on.

When the policy allows more than before (a new host, capability or forge tool, or another sandbox image), `zero up` prints what is new and asks:

```
policy widens for zero-app:
  network example.com
  tool create_merge_request
  image (dev image) -> ghcr.io/acme/sandbox:1
approve? [y/N]
```

The image is part of the approved policy, not only the `build:` Containerfile: a changed `image:` (from the team config or your own) is the same question, with the old and the new image. Removing a tool or a host is not a question.

- `zero up --approve` prints the same lines and answers yes.
- Without a terminal and without `--approve`, `zero up` refuses.
- A policy that allows less is applied without a question.
- A workspace without a `policy:` block gets a first-run question. zero shows the policy it is about to write. Your yes there approves what was shown; anything beyond it still asks.

### ci.run

Without `ci.run`, the push gate adds `ci.skip` to every push, so no pipeline runs agent code on your runners.

With `ci.run`, a push starts the pipeline, with one exception. While the agent's branch changes a pipeline definition, the pipeline is still skipped and the push output says so, so a human starts it after reviewing the change. A pipeline definition is the project's CI configuration file (default `.gitlab-ci.yml`), everything under `.gitlab/`, and every `.yml` or `.yaml` file.

`ci.run` also lets the access read the whole repository of the project through the API.

### gitlab.mr.create

A merge request starts a merge request pipeline, and GitLab offers no way to skip it. That is why zero refuses this capability without `ci.run`:

```
policy: gitlab.mr.create needs ci.run: a merge request opened by the agent starts a pipeline; add ci.run or take gitlab.mr.create out
```

With the default policy you open the merge request yourself.

## GitLab tools

The GitLab MCP tools of a workspace are its `policy.tools`:

```yaml {filename="~/.config/zero/config.yaml"}
workspaces:
  team:
    directories: [...]
    policy:
      tools: [default]
  small:
    directories: [...]
    policy:
      tools: [get_project, list_branches]
```

A top-level `tools:` key is refused; move it into `policy:`.

`default` stands for 15 read tools: projects, files, branches, tags, commits, merge requests, pipelines, jobs, work items and labels. The GitLab access gets the permissions these tools need, on top of the capabilities. A changed list applies at the next `zero up`. An unknown tool name stops every zero command until you correct it.

With LiteLLM set ([models](#models-through-litellm-optional)), the agent reaches these tools through the LiteLLM:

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

## MCP servers through the relay (ADR 0098, #419)

A server outside the model proxy is granted in the workspace policy. The sandbox calls zero's relay on the host; the relay holds the upstream token, so the sandbox never sees it.

The grant is in the workspace's `policy:` block in `~/.config/zero/config.yaml`, under `workspaces.<name>`:

```yaml {filename="~/.config/zero/config.yaml"}
workspaces:
  app:
    directories: [...]
    policy:
      mcp_servers:
        - name: kube-readonly
          url: http://127.0.0.1:18093/mcp   # https, or http to 127.0.0.1 or localhost only (ADR 0101)
          token_env: KUBE_TOKEN     # env var on the host; required by validation
          tools:
            - pods_list_in_namespace
            - pods_get
```

The server's token comes from `mcp_tokens` in your local file, `~/.local/state/zero/local.yaml` (not the team config):

```yaml {filename="~/.local/state/zero/local.yaml"}
mcp_tokens:
  kube-readonly: pass show KUBE_RO_TOKEN   # a command, no shell; set it with zero config set --global mcp_tokens.kube-readonly COMMAND
```

`mcp_tokens.<name>` binds by server name: it is used for the `mcp_servers` entry with that `name`. The command runs at each request, with no shell, and is never printed. If the command is not set, the relay reads `token_env` from the host environment instead. `token_env` is required even when the command is set.

- A URL is `https`, or `http` to `127.0.0.1` or `localhost` (a server on the same machine). Any other `http` URL is refused. A server on the machine needs no TLS front (ADR 0101).
- A new server, or a widened tool list, asks at `zero up`. Without a terminal the run stops with "the policy widening needs an answer" and changes nothing. `zero up --approve` accepts it.
- Only the granted tools are listed to opencode and only they are called. An ungranted tool returns HTTP 403 "tool not granted to this workspace". An ungranted server or a wrong gate key returns 403.
- The sandbox gets one `mcp.servers` entry with the relay URL. Its environment and files hold no upstream URL or token.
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

Each skill lands in `~/.local/state/zero/skills/litellm/<name>/`, with its `SKILL.md`. Naming that folder under `skills:` does NOT work today: `skills:` refuses any path outside the workspace's `directories:` (ADR 0049), and this folder is outside them, so `zero up` stops with an error. Open, see #565. zero does not run a skill's files; the agent only reads them, read-only in the sandbox. A skill is refused when its archive has a path that leaves its folder, a symlink, an absolute or backslash name, a file over 2 MiB, more than 16 MiB unpacked, more than 200 entries, or no `SKILL.md` at its root. A failed pull keeps the previous copy. Your sign-in is never given to a sandbox, and an LLM API key cannot read the hub (LiteLLM returns 403).

Instructions (text files the agent always reads) and skills (directories with a `SKILL.md`) are set in zero's configuration:

```yaml {filename="~/.config/zero/config.yaml"}
workspaces:
  team:
    directories: [...]
    instructions: [~/zero/instructions/review.md]
    skills: [~/zero/skills/go-review]
```

`zero up` copies them into the sandbox and tells opencode about them:

```text
instructions: review.md, read-only
skills: go-review, read-only
```

The agent can read them and cannot change them. A changed or removed entry applies at the next `zero up`. `zero workspace inspect NAME` shows both lists. A missing path, a skill directory without `SKILL.md`, or two entries with the same name stop every zero command until you correct it.

Limits:

- Only opencode is told about them. Other tools in the sandbox find the files under `/tmp/zero-input/.zero/` and nothing more.
- A skill is offered to the model only if its `SKILL.md` has a `description`.
- They count toward the input size limit (`zero up --max-input`), need the directory that `zero install` creates, and do not work with the MicroVM backend (`vm`).
- zero does not touch a repository's own `opencode.json`. opencode combines the lists of both.
- A link is followed: the file or directory it points to is copied under the link's name.
- If the sandbox already has an opencode user config that zero did not write, zero leaves it alone and says so.

### zero's own instructions

Every sandbox also gets a file that zero writes itself: `~/.config/zero/zero.md` in the sandbox. It tells the agent that it runs in a zero sandbox on your behalf, what the policy limits, which branches it may push, and what to do when zero refuses a push. Its text follows the capabilities of the workspace (for example, it tells the agent how to open a merge request only with `gitlab.mr.create`). Your own instructions load in addition to it.

zero names this file only in the opencode config. The file is also written for Claude Code and the Copilot CLI, but zero does not name it to them, so they do not load it.

## Models through LiteLLM (optional)

LiteLLM is optional. Without it, the sandbox uses the Copilot login of the host's opencode ([Model providers](../providers/)). With it, the sandbox holds no provider login: it reaches the models of your LiteLLM only. zero runs no LiteLLM of its own. Set the URL in your personal file, and the models of each workspace in the team config:

```yaml
# ~/.config/zero/config.yaml (team config)
workspaces:
  app:
    directories: [...]
    models: [economy, ollama/llama3.2:3b]   # exact names, as your LiteLLM lists them
    model: economy                          # optional: the default model
```

```sh
zero config set --global litellm https://llm.example.com   # personal: local.yaml, never the team config
zero auth login litellm --endpoint https://llm.example.com
```

**Names.** A model is named as the LiteLLM lists it, for example `economy` or `ollama/llama3.2:3b`. zero does not read a provider from the name and keeps no list of providers. The proxy decides which names exist and enforces the grant: a key for `economy` is refused for any other model.

- There are no wildcards. `ollama/*` is refused.
- The values `all-proxy-models`, `all-team-models` and `no-default-models` are refused. LiteLLM reads them as a grant to all or no models, so zero refuses them in `models:` and at mint.
- A name is listed once.

**Which models a workspace gets.**

| `models:` in the workspace | Gets |
|---|---|
| no `models:` key | every model the proxy lists for your sign-in, in the proxy's order |
| `models: [a, b]` | exactly `a` and `b` |
| `models: []` | no models |

With no `models:` key, `zero up` lists the models of your sign-in and prints how many, and that it is all of them. If the proxy lists none, `zero up` fails and makes no key. A check of a grant that is refused at the proxy shows as the proxy's error.

**`model`.** It must be one of the workspace's `models:`. opencode starts with it. Without `model:`, zero names the first chat model the proxy lists, and prints which one; set `model:` to choose. `zero copilot` and `zero claude` use it when you give no `--model`. `--model` still wins; for opencode, a repository's own `opencode.json` wins too.

**What `zero up` does.** It makes a key for this sandbox at your LiteLLM ([ADR 0105](https://github.com/Breee/z3r0/blob/main/docs/adr/0105-external-litellm-native-sign-in-and-per-sandbox-keys.md)). The key holds the names above, lasts at most 7 days, and is deleted on `zero rm`.

**First connection.** Sign in once with `zero auth login litellm`. The LiteLLM keeps its own provider logins (for example a Copilot account) on its own web page; zero does not hold them.

**Behaviour.**

- `zero doctor` checks the LiteLLM sign-in (`AI model service: sign-in`) and warns on a plaintext sign-in (`PlaintextLogin`).
- With `litellm` set, the host's Copilot token is never given to the sandbox.
- The sandbox holds a placeholder for its key, not the key. The placeholder is replaced with the key only on the way to the proxy.
- From the sandbox, only the LiteLLM's model routes are reachable. The model hosts are not, and neither are opencode's free models or Copilot inside VS Code.
- Of the proxy, the sandbox reaches the model list and the model calls only. Its keys, users, credentials and settings are refused.
- `zero down` and `zero rm` delete the key at the proxy.
- A key lives 7 days. `zero up` keeps it. It makes a new key when less than 12 hours are left, when the workspace's models or tools changed, for a new or started sandbox, and whenever the key at the proxy or its credential in the sandbox is not what zero made.
- `zero copilot` and `zero claude` need a model here, for example `zero copilot --model economy`. `zero claude` works only in such a workspace.

**Without LiteLLM.** Nothing above applies: a workspace with no `models:` and no `litellm` uses the host's Copilot login ([Model providers](../providers/#without-litellm-the-default)).

## Background

- [Policy source and lifecycle](https://github.com/Breee/z3r0/blob/main/docs/architecture/07a-policy-sources-and-lifecycle.md)
- [ADR 0035: pushes skip the pipeline](https://github.com/Breee/z3r0/blob/main/docs/adr/0035-ci-skip-by-default.md)
- [ADR 0044: merge request creation needs ci.run](https://github.com/Breee/z3r0/blob/main/docs/adr/0044-merge-request-creation-needs-ci-run.md)
- [ADR 0045: ci.run skips while the branch changes the pipeline definition](https://github.com/Breee/z3r0/blob/main/docs/adr/0045-ci-run-skips-while-the-branch-changes-the-pipeline-definition.md)
