---
title: Policy
weight: 3
description: Hosts, capabilities and tools of a workspace.
---

The rules say which hosts the sandbox reaches and what the agent's access may do. They are in a file in the repository:

```yaml {filename=".zero/policy.yaml"}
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
```

Without the file a project gets the capabilities above and no extra host. The GitLab host and the model endpoint are always reachable.

## Who can change it

zero reads the file from your checkout on the host, never from the sandbox. The agent can edit its copy and push it. That has no effect until you check out its branch on the host and run `zero up`.

When the file allows more than before (a new host or capability), `zero up` prints what is new and asks:

```
policy widens for zero-app:
  + network example.com
approve? [y/N]
```

At the first run of a new workspace zero shows the policy it is about to write; your yes there is the approval of what was shown, and anything beyond it still asks.

`zero up --approve` prints the same lines and answers yes. Without a terminal and without `--approve`, `zero up` refuses. A policy that allows less is applied without a question. An unknown key or capability stops `zero up`; zero never falls back to a wider policy.

A workspace with several repositories gets the union of their policies.

## Hosts

Each entry under `network.allow` opens HTTPS (port 443) to that host, read-only. Everything else is blocked.

A change to the file takes effect at the next `zero up`, also on a running sandbox: a new host is reachable after the approval, a removed host is refused from then on.

## Capabilities

| Capability | Default | What the agent can do |
|---|---|---|
| `git.read` | yes | read and clone the projects of the workspace |
| `git.commit` | yes | commit in the sandbox |
| `git.push` | yes | push to `zero/<workspace>` through the push gate |
| `gitlab.issue.read` | yes | read issues |
| `gitlab.mr.read` | yes | read merge requests |
| `gitlab.pipeline.read` | yes | read pipelines and jobs |
| `ci.run` | no | pushes may start a pipeline |
| `gitlab.mr.create` | no | open merge requests; only together with `ci.run` |

### ci.run

Without `ci.run` the push gate adds `ci.skip` to every push, so no pipeline runs agent code on your runners.

With `ci.run` a push starts the pipeline, with one exception: while the agent's branch changes a pipeline definition, the pipeline is still skipped and the push output says so. A human starts it after a look at the change. Pipeline definition means the project's CI configuration file (default `.gitlab-ci.yml`), everything under `.gitlab/` and every `.yml` or `.yaml` file.

`ci.run` also lets the access read the whole repository of the project through the API.

### gitlab.mr.create

A merge request starts a merge request pipeline, and GitLab has no way to skip it. That is why this capability is refused without `ci.run`:

```
.zero/policy.yaml: gitlab.mr.create needs ci.run: a merge request opened by the agent starts a pipeline; add ci.run or take gitlab.mr.create out
```

With the default policy you open the merge request yourself.

## Tools

The GitLab MCP tools of a workspace are set in zero's own configuration, not in the repository:

```yaml {filename="~/.config/zero/config.yaml"}
workspaces:
  team:
    directories: [...]
    tools: [default]
  small:
    directories: [...]
    tools: [get_project, list_branches]
```

`default` stands for 15 read tools (projects, files, branches, tags, commits, merge requests, pipelines, jobs, work items, labels). The access gets the permissions these tools need on top of the capabilities. A changed list takes effect at the next `zero up`. An unknown tool name stops every zero command until it is corrected.

With the [AI model service](#models-through-the-ai-model-service) on, the agent reaches these tools through the service:

- zero makes a second GitLab access for the workspace's projects that can do only what the listed tools need. It stays on the host; the sandbox never holds it.
- The sandbox's own access gets no tool permissions.
- opencode in the sandbox sees one MCP server, `gitlab`, with the listed tools and no other. Their names start with `gitlab_<workspace>-`.
- `zero status` shows the list. `zero pause` and `zero rm` revoke the access.

Limits:

- A new or changed list restarts the AI model service at `zero up`; every sandbox that uses it waits about 20 seconds.
- The tool access lasts two days and is renewed at `zero up` only.
- No record per tool call. Only opencode is told about the server.

{{< callout type="warning" >}}
Without the AI model service the list only decides what the access may do. The sandbox cannot reach GitLab's MCP endpoint, so the agent has no GitLab MCP tools.
{{< /callout >}}

## Instructions and skills

Instructions (text files the agent always reads) and skills (directories with a `SKILL.md`) of a workspace are set in the same file:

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

The agent can read them and cannot change them. A changed or removed entry takes effect at the next `zero up`; `zero status` shows both lists. A path that does not exist, a skill directory without `SKILL.md` or two entries with the same name stop every zero command until corrected.

Limits:

- Only opencode is told about them. Other tools in the sandbox find the files under `/tmp/zero-input/.zero/` and nothing more.
- A skill is offered to the model only if its `SKILL.md` has a `description`.
- They count into the size limit of input directories (`zero up --max-input`), need the directory `zero install` creates, and do not work with `--vm`.
- zero does not touch a repository's own `opencode.json`; opencode combines the lists of both.
- A path that is a link is followed: the file or directory it points to is copied, under that name.
- If the sandbox already has an opencode user config that zero did not write, zero leaves it alone and says so.

## Models through the AI model service

By default the sandbox uses the Copilot login of the host's opencode. With the AI model service, the sandbox holds no provider login at all: it reaches models only through LiteLLM, which zero starts on your machine. This is set in zero's own configuration:

```yaml
# ~/.config/zero/config.yaml
parts:
  models: litellm
providers: [github_copilot]
workspaces:
  app:
    directories: [...]
    models: [github_copilot/*]
    model: github_copilot/claude-haiku-4.5   # optional: the default model
```

`model` must be one of the workspace's models. opencode starts with it, and `zero copilot` and `zero claude` use it when you give no `--model`. `--model` still wins; for opencode a repository's own `opencode.json` wins too.

Other providers take a key: `openai`, `anthropic`, `openrouter`. Name the provider and a command that prints its key. zero runs the command at `zero up` of a workspace with models and hands the key to the service; the key is in no file of zero and not in the sandbox. The command is split at spaces and run without a shell, so quotes, pipes and variables do not work (put them into a script and name that). It has 30 seconds.

```yaml
providers: [github_copilot, openrouter]
provider_keys:
  openrouter: pass show OPENROUTER_API_KEY
```

A changed key makes the service anew (about 20 s). `zero doctor` runs the commands (`AI model service: provider keys`).

`zero up` then starts the service (two containers, on `127.0.0.1:18096`), makes a key for this sandbox that is good for the listed models only, and writes the model list for opencode:

```
models: 64 through the model proxy (github_copilot/*)
```

Once, connect your Copilot account to the service: open `http://127.0.0.1:18096/ui/` (or run `zero ui` and follow Parts to the service's page), user `admin`, password in `~/.local/state/zero/parts/models.key`, then Models + Endpoints, LLM Credentials, Connect. Until then `zero up` says that no answer will come.

- The service runs under Docker (`docker compose`); `zero doctor` checks that this command runs (`AI model service: container tool`) and that the provider is connected in the service (`AI model service: sign-in`). Another compose command can be named in `ZERO_COMPOSE`. Sandboxes keep their own container tool.
- The sandbox holds a placeholder for its service key, not the key. The placeholder is swapped for the key only on the way to the service.
- From the sandbox only the service is reachable for models; the model hosts are not, also not opencode's free models and not Copilot inside VS Code.
- Of the service the sandbox reaches the model list and the model calls only. Its keys, users, credentials and settings are refused.
- `zero pause` and `zero rm` delete the key at the service. A key lives 7 days. `zero up` keeps it and makes a new one when less than 12 hours are left, when the models or tools of the workspace changed, for a new or started sandbox, and whenever the key at the service or its credential in the sandbox is not as zero made it.
- `zero copilot` and `zero claude` need a model here: `zero copilot --model github_copilot/claude-haiku-4.5`. `zero claude` works only in such a workspace.
- A workspace without `models` works as before.

## Background

- [Policy source and lifecycle](https://github.com/Breee/z3r0/blob/main/docs/architecture/07a-policy-sources-and-lifecycle.md)
- [ADR 0035: pushes skip the pipeline](https://github.com/Breee/z3r0/blob/main/docs/adr/0035-ci-skip-by-default.md)
- [ADR 0044: merge request creation needs ci.run](https://github.com/Breee/z3r0/blob/main/docs/adr/0044-merge-request-creation-needs-ci-run.md)
- [ADR 0045: ci.run skips while the branch changes the pipeline definition](https://github.com/Breee/z3r0/blob/main/docs/adr/0045-ci-run-skips-while-the-branch-changes-the-pipeline-definition.md)
