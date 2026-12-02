---
title: Security
weight: 5
description: What the agent can do, what it cannot do and what is still open.
---

zero assumes that the agent can be turned against you: by a prompt hidden in an issue, by a dependency, by a mistake of the model. So nothing depends on the agent behaving well. Every check runs outside the sandbox.

## What the agent has

- a copy of the repositories and input directories of its workspace
- network access to the workspace's projects on the GitLab host (API and git fetch, nothing else on that host; with the identity part: the API only, git goes through the push gate), the model endpoint and the hosts in the [rules](../policy)
- GitLab access for exactly the projects of the workspace, with the permissions of the rules, valid for one to two days (it ends at midnight UTC of the day after tomorrow) and renewed while the sandbox runs
- one way to hand over work: `git push` to `zero/<workspace>`

## What it cannot do

| The agent cannot | Because |
|---|---|
| read your home directory, SSH keys or other repositories | it runs in an OpenShell sandbox with its own file system |
| read its own GitLab access | the sandbox holds a placeholder; the real access is put into the request outside the sandbox |
| fetch or push with the identity part without being the sandbox | zero keeps the GitLab access in its own state; the gate serves fetch and push of the workspace's repositories only to a request that carries the access granted to the sandbox's identity, and adds the access toward GitLab itself |
| reach a host that is not allowed | all traffic passes the sandbox proxy; other hosts are blocked |
| push to `main`, another branch or a tag, or delete a branch | the push gate allows `zero/<workspace>` and branches below it only; a direct push to GitLab is blocked |
| start a pipeline with its code | the push gate adds `ci.skip` and refuses push options, unless the rules grant `ci.run` |
| open a merge request | the access has no permission for it, unless the rules grant `gitlab.mr.create` |
| widen its own rules | the rules are read from your host checkout and wider ones need your approval (at the first run: your yes to the rules shown) |
| keep access after you stop | `zero pause` and `zero rm` revoke the access |

These points are tested against a running sandbox by [`tests/attacks/forge.sh`](https://github.com/Breee/z3r0/blob/main/tests/attacks/forge.sh). Every decision of the push gate is written to `~/.local/state/zero/zero-<name>/gate.log`. Requests the gate refuses are written there too, and to the journal of `zero-cp` (`journalctl --user -u zero-cp`). One push may be 2 GiB at most, may pause for two minutes at most and takes 30 minutes at most; a sandbox has two pushes at a time.

Text that `zero` prints from a sandbox (unpushed work, notes, error messages, `zero logs`) has its control characters removed, so the agent cannot repaint your terminal. The opencode screen of `zero opencode` and the answers of `zero run` come from opencode inside the sandbox, like any ssh session, and are not filtered by `zero`: while such a command runs, a program in the sandbox can write to your terminal.

## What you have to do

- **Review the branch before you run anything from it.** Code of the agent runs with your rights as soon as you check out its branch and run tools on it: hooks, `Makefile`, `.envrc`, editor tasks, tests.
- **Protect the default branch in GitLab.** No direct push, no force push, merge only with a green pipeline, protected CI variables. `zero doctor` reports what is missing.
- **Grant `ci.run` only where the runners can take it.** With it, tests written by the agent run on your runners.

## Known open points

| Open point | Effect | Tracked |
|---|---|---|
| Data can leave through an allowed host | the agent can send data to an allowed host under an account of its own; keep `network.allow` short | [#37](https://github.com/Breee/z3r0/issues/37) |
| Text from outside reaches the agent unmarked | an issue or merge request comment of a stranger can carry instructions for the agent | [#110](https://github.com/Breee/z3r0/issues/110) |
| `zero ui` is open to every program of your user | any program running as you on this machine can open the read-only page; it shows what `zero ls` and `zero status` show, no access or key. The AI model service's own page is reached below `/litellm/` of the same port; it keeps its own login, and after that login it can change the service's settings | [ADR 0053](https://github.com/Breee/z3r0/blob/main/docs/adr/0053-read-only-api-and-ui-on-their-own-loopback-port.md) |
| Under podman an image from an allowed registry runs without a signature check | `zero install` writes podman's image policy for the system user: every registry is refused except a fixed list, and an image from that list is accepted unsigned. The list holds `quay.io/ai-openshell`, the source of OpenShell's own images | [ADR 0063](https://github.com/Breee/z3r0/blob/main/docs/adr/0063-openshell-0-1-10-images-from-quay-io-ai-openshell.md), [ADR 0069](https://github.com/Breee/z3r0/blob/main/docs/adr/0069-image-checking-is-the-hosts-choice-zero-makes-it-one-switch.md), [attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md) |
| The agent can force-push its own branch | history of `zero/<workspace>` can be rewritten; other branches are not affected | [attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md) |
| `ci.run` together with `gitlab.mr.create` | a merge request opened by the agent through the API runs a changed pipeline definition | [ADR 0045](https://github.com/Breee/z3r0/blob/main/docs/adr/0045-ci-run-skips-while-the-branch-changes-the-pipeline-definition.md) |
| A foreign access can be sent to the workspace's own projects | the GitLab host is reachable for the workspace's projects only, but OpenShell cannot tell whose access a request carries | [ADR 0046](https://github.com/Breee/z3r0/blob/main/docs/adr/0046-forge-egress-limited-to-the-workspaces-projects.md) |
| With the AI model service: it sees every prompt and holds the Copilot connection | a compromised service image reads both; it runs under Docker, a daemon with root rights. The image is pinned by digest | [ADR 0049](https://github.com/Breee/z3r0/blob/main/docs/adr/0049-zero-cp-is-the-one-front-door-one-config-file.md), [ADR 0051](https://github.com/Breee/z3r0/blob/main/docs/adr/0051-opt-in-parts-run-under-docker-until-podman-has-health-checks.md) |
| With your own LiteLLM behind the AI model service | its key is in the service's environment, readable with `docker inspect` by everyone who may use Docker here; zero adds no sandbox rule for it and hands the sandbox no key of it (checked in PoC 46 and by `tests/attacks/endpoint.sh`, not yet run against a live sandbox). `http://` needs `allow_http: true` in the config | [ADR 0072](https://github.com/Breee/z3r0/blob/main/docs/adr/0072-own-litellm-endpoint-behind-the-model-proxy.md), `tests/attacks/endpoint.sh` |
| GitLab MCP tools only with the AI model service | with it, the listed tools go through the service with an access of its own that stays on the host; no record per tool call; the access is renewed at `zero up` only. Without it the agent has no MCP tool | [ADR 0055](https://github.com/Breee/z3r0/blob/main/docs/adr/0055-workspace-tools-go-through-the-model-proxy-when-it-is-on.md), [#178](https://github.com/Breee/z3r0/issues/178) |

## With the identity part

With `zero install --identity` no GitLab access for git is stored in OpenShell or in the sandbox. `git fetch` and `git push` both go through the gate, and fetches are written to `gate.log` with the sandbox's identity. Without the identity part nothing changes. Git LFS is not covered. Sandboxes in a VM keep the stored access.

## Background

- [Core security invariants](https://github.com/Breee/z3r0/blob/main/docs/architecture/02-core-security-invariants.md)
- [Attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md)
- [ADR 0030: push gate](https://github.com/Breee/z3r0/blob/main/docs/adr/0030-push-gate.md)
- [ADR 0070: fetch and push through the gate with the identity part](https://github.com/Breee/z3r0/blob/main/docs/adr/0070-git-fetch-and-push-through-the-gate-with-the-identity-part.md)
- [Known limitations](https://github.com/Breee/z3r0/blob/main/ai-docs/caveats.md)
