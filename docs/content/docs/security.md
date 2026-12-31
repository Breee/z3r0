---
title: Security
weight: 80
description: The agent's reach, the checks outside the sandbox, and the open points.
---

zero assumes the agent can be turned against you. The cause could be a prompt hidden in an issue, a dependency, or a plain model error. zero therefore does not rely on the agent behaving well. Every check runs outside the sandbox.

## What the agent has

- a copy of the repositories and input directories of its workspace
- network access to the workspace's GitLab projects through the GitLab host's API, and to git fetch, and to the model endpoint and the hosts in the [rules](../policy). With the identity part, git goes through the push gate instead of direct fetch. Without it, a fetch through the gate is refused with "fetch through the gate needs the identity part, which is off; turn it on: sudo zero install --identity".
- GitLab access for exactly the projects of the workspace, with the permissions the rules grant. The access is valid for one to two days (it ends at midnight UTC of the day after next) and is renewed while the sandbox runs.
- one way to hand over work: `git push` to a new `zero/<topic>` branch per merge request

## What the agent cannot do

| The agent cannot | Because |
|---|---|
| read your home directory, SSH keys or other repositories | it runs in an OpenShell sandbox with its own file system |
| read its own GitLab access | the sandbox holds a placeholder. The real access is added to the request outside the sandbox. |
| fetch or push with the identity part without being the sandbox | zero keeps the GitLab access in its own state. The gate serves fetch and push of the workspace's repositories only to a request that carries the access granted to the sandbox's identity. The gate adds the access toward GitLab. |
| reach a host that is not allowed | all traffic goes through the sandbox proxy. Other hosts are blocked. |
| push to `main`, another branch or a tag, or delete a branch | the push gate allows a new `zero/<topic>` (one path segment) and updates only the `zero/<topic>` branches its workspace created (ADR 0085). A direct push to GitLab is blocked. |
| start a pipeline with its code | the push gate adds `ci.skip` and refuses push options, unless the rules grant `ci.run` |
| open a merge request | the access has no permission for it, unless the rules grant `gitlab.mr.create` |
| widen its own rules | the rules are read from your host checkout. Wider rules need your approval: at the first run, your yes to the rules shown. |
| keep access after you stop | `zero down` and `zero rm` revoke the access |

[`tests/attacks/forge.sh`](https://github.com/Breee/z3r0/blob/main/tests/attacks/forge.sh) tests these points against a running sandbox.

Every decision of the push gate is written to `~/.local/state/zero/<ID>/gate.log` (`zero ps` names the workspace). Refused requests are written there too, and to the journal of `zero-cp` (`journalctl --user -u zero-cp`).

Limits on a push: at most 2 GiB, at most two minutes of pause, at most 30 minutes in total. A sandbox may run two pushes at a time.

Output that `zero` prints from a sandbox (unpushed work, notes, error messages, `zero logs`) has its control characters removed. The agent therefore cannot repaint your terminal through that output.

The screens of `zero opencode` and `zero run` are different. They come from opencode inside the sandbox, the same way an ssh session does. `zero` does not filter them. While such a command runs, a program in the sandbox can write to your terminal.

## What you have to do

- **Review a branch before you run anything from it.** The agent's code runs with your rights once you check out its branch and run tools on it. That includes hooks, `Makefile`, `.envrc`, editor tasks and tests.
- **Protect the default branch in GitLab.** Allow no direct or forced push. Merge only with a green pipeline. Protect the CI variables. `zero doctor` reports what is missing.
- **Grant `ci.run` only where your runners can take it.** With it, tests written by the agent run on your runners.

## Open points

Each row is a risk we know about and have not closed. The right column links to the issue, ADR or attack path that tracks it.

| Open point | Effect | Tracked |
|---|---|---|
| Data can leave through an allowed host | the agent can send data to an allowed host under an account of its own. Keep `network.allow` short. | [#37](https://github.com/Breee/z3r0/issues/37) |
| Text from outside reaches the agent unmarked | a comment on an issue or merge request by a stranger can carry instructions for the agent | [#110](https://github.com/Breee/z3r0/issues/110) |
| The API socket is open to every program of your user | any program running as you can call the API on `$XDG_RUNTIME_DIR/zero/zero-cp.sock`, approve a widened policy and remove a workspace with `confirm`. The socket is owned by you (0600 in a 0700 directory); browsers are refused; the sandbox cannot reach it. A token file would not help: the same user can read it. | [ADR 0096](https://github.com/Breee/z3r0/blob/main/docs/adr/0096-local-api-on-a-unix-socket.md) |
| Under podman, an image from an allowed registry runs without a signature check | `zero install` writes podman's image policy for the system user. Every registry is refused except a fixed list. An image from that list is accepted unsigned. The list holds `quay.io/ai-openshell`, the source of OpenShell's own images. | [ADR 0063](https://github.com/Breee/z3r0/blob/main/docs/adr/0063-openshell-0-1-10-images-from-quay-io-ai-openshell.md), [ADR 0069](https://github.com/Breee/z3r0/blob/main/docs/adr/0069-image-checking-is-the-hosts-choice-zero-makes-it-one-switch.md), [attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md) |
| The agent can force-push its own branch | the history of its `zero/<topic>` branches can be rewritten. Other branches are not affected. | [attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md) |
| `ci.run` together with `gitlab.mr.create` | a merge request the agent opens through the API runs a changed pipeline definition | [ADR 0045](https://github.com/Breee/z3r0/blob/main/docs/adr/0045-ci-run-skips-while-the-branch-changes-the-pipeline-definition.md) |
| A foreign access can be sent to the workspace's own projects | the GitLab host is reachable for the workspace's projects only, but OpenShell cannot tell whose access a request carries | [ADR 0046](https://github.com/Breee/z3r0/blob/main/docs/adr/0046-forge-egress-limited-to-the-workspaces-projects.md) |
| AI model service: it sees every prompt and holds the Copilot connection | a compromised service image can read both. The service runs under Docker (a daemon with root rights) when it is there, else under podman compose (rootless). The image is pinned by digest. | [ADR 0049](https://github.com/Breee/z3r0/blob/main/docs/adr/0049-zero-cp-is-the-one-front-door-one-config-file.md), [ADR 0051](https://github.com/Breee/z3r0/blob/main/docs/adr/0051-opt-in-parts-run-under-docker-until-podman-has-health-checks.md), [ADR 0100](https://github.com/Breee/z3r0/blob/main/docs/adr/0100-the-model-proxy-runs-under-podman-when-docker-is-not-there.md) |
| Your own LiteLLM behind the AI model service | its key sits in the service's environment. Anyone who may use Docker here can read it with `docker inspect`. zero adds no sandbox rule for it and gives the sandbox no key of it. PoC 46 checked this. `tests/attacks/endpoint.sh` ran once against a live sandbox (#207 PROOF, zero at origin/main 64c59c4 plus the PR #380 fix, a local test endpoint with one model): `tests/attacks/endpoint.sh <sandbox> mine` gave 5 PASS, 0 FAIL (plain http refused by the config check, endpoint key not in the sandbox, endpoint host and other hosts unreachable from the sandbox, endpoint models listed through zero's proxy as the control). `http://` needs `allow_http: true` in the config. | [ADR 0072](https://github.com/Breee/z3r0/blob/main/docs/adr/0072-own-litellm-endpoint-behind-the-model-proxy.md), `tests/attacks/endpoint.sh` |
| GitLab MCP tools only with the AI model service | the listed tools go through the service, with an access of their own that stays on the host. No record is kept per tool call. The access is renewed while `zero-cp` runs and the sandbox is up (`zero up` renews it too). Without the service the agent has no MCP tool. | [ADR 0055](https://github.com/Breee/z3r0/blob/main/docs/adr/0055-workspace-tools-go-through-the-model-proxy-when-it-is-on.md), [#178](https://github.com/Breee/z3r0/issues/178) |

## With the identity part

With an external SPIRE server (`identity.external` in `/etc/zero/setup.yaml`), zero runs no SPIRE server and creates no local CAs; the trust root and the agent's key are the ones you configured, and the server is the one that attests sandboxes.

With `zero install --identity`, no GitLab access for git is stored in OpenShell or in the sandbox. `git fetch` and `git push` both go through the gate. Each fetch is written to `gate.log` with the sandbox's identity. Without the identity part, nothing changes. Git LFS is not covered. Sandboxes in a VM keep the stored access.

## Background

- [Core security invariants](https://github.com/Breee/z3r0/blob/main/docs/architecture/02-core-security-invariants.md)
- [Attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md)
- [ADR 0030: push gate](https://github.com/Breee/z3r0/blob/main/docs/adr/0030-push-gate.md)
- [ADR 0070: fetch and push through the gate with the identity part](https://github.com/Breee/z3r0/blob/main/docs/adr/0070-git-fetch-and-push-through-the-gate-with-the-identity-part.md)
- [Known limitations](https://github.com/Breee/z3r0/blob/main/ai-docs/caveats.md)
