---
title: Security
weight: 80
description: "What the agent can and cannot do, what you must do, and what is still open."
---

zero assumes the agent can be turned against you: by a prompt in an issue, a dependency, or a plain model error. zero does not rely on the agent behaving. Every check runs outside the sandbox.

## What the agent has

- a copy of the repositories and input directories of its workspace
- network access to the workspace's GitLab projects, to the model endpoint and to the hosts in the [policy](../policy/)
- GitLab access for exactly those projects, with the permissions the policy grants. It lasts up to 2 days and is renewed while the sandbox runs
- one way to hand over work: `git push` to a `zero/<topic>` branch

## What the agent cannot do

| The agent cannot | Because |
|---|---|
| read your home directory, SSH keys or other repositories | it runs in an OpenShell sandbox with its own file system |
| read its GitLab access | the sandbox holds a placeholder; the real access is added outside |
| push to `main`, another branch or a tag, or delete a branch | the push gate allows a new `zero/<topic>` and updates only branches its workspace created |
| start a pipeline with its code | the push gate adds `ci.skip` and refuses push options, unless the policy grants `ci.run` |
| open a merge request | the access has no permission for it, unless the policy grants `gitlab.mr.create` |
| reach a host that is not allowed | all traffic goes through the sandbox proxy |
| widen its own policy | the policy is read from your host; a wider one needs your yes |
| keep access after you stop | `zero down` and `zero rm` revoke it |

Every decision of the push gate goes to `~/.local/state/zero/<ID>/gate.log`, and refused requests also to the journal of `zero-cp` (`journalctl --user -u zero-cp`).

Limits on a push: 2 GiB at most, 2 minutes of pause at most, 30 minutes in total. A sandbox runs at most two pushes at a time.

Output that zero prints from a sandbox (unpushed work, `zero logs`, error messages) has its control characters removed. The screens of `zero opencode` and `zero run` come from opencode inside the sandbox and are not filtered.

## What you must do

- **Review a branch before you run anything from it.** The agent's code runs with your rights once you check it out. That includes hooks, `Makefile`, `.envrc`, editor tasks and tests.
- **Protect the default branch in GitLab.** No direct or forced push; merge only with a green pipeline; protect the CI variables. `zero doctor` reports what is missing.
- **Grant `ci.run` only where your runners can take it.** Then tests the agent writes run on your runners.

## Open points

| Open point | Effect | Tracked | Tracked |
|---|---|---|
<<<<<<< HEAD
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
=======
| Data can leave through an allowed host | the agent can send data to an allowed host under an account of its own. Keep `network.allow` short | [#37](https://github.com/Breee/z3r0/issues/37) | [#37](https://github.com/Breee/z3r0/issues/37) |
| Text from outside reaches the agent unmarked | a comment on an issue or merge request can carry instructions for the agent | [#110](https://github.com/Breee/z3r0/issues/110) | [#110](https://github.com/Breee/z3r0/issues/110) |
| The API socket is open to every program of your user | any program you run can call the API on `$XDG_RUNTIME_DIR/zero/zero-cp.sock`. The socket is 0600 in a 0700 directory; the sandbox cannot reach it | [ADR 0096](https://github.com/Breee/z3r0/blob/main/docs/adr/0096-local-api-on-a-unix-socket.md) | [ADR 0096](https://github.com/Breee/z3r0/blob/main/docs/adr/0096-local-api-on-a-unix-socket.md) |
| Podman accepts unsigned images from a fixed list | `zero install` writes podman's image policy: every registry is refused except a fixed list, which holds only `quay.io/ai-openshell` (OpenShell's images). Images from that list run without a signature check |  | [ADR 0063](https://github.com/Breee/z3r0/blob/main/docs/adr/0063-openshell-0-1-10-images-from-quay-io-ai-openshell.md), [ADR 0069](https://github.com/Breee/z3r0/blob/main/docs/adr/0069-image-checking-is-the-hosts-choice-zero-makes-it-one-switch.md), [attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md) |
| The agent can force-push its own branch | the history of its `zero/<topic>` branches can be rewritten. Other branches are not affected | [attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md) | [attack paths](https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md) |
| `ci.run` with `gitlab.mr.create` | a merge request the agent opens through the API runs a changed pipeline definition |  | [ADR 0045](https://github.com/Breee/z3r0/blob/main/docs/adr/0045-ci-run-skips-while-the-branch-changes-the-pipeline-definition.md) |
| A foreign access can reach the workspace's projects | GitLab is reachable for the workspace's projects only, but OpenShell cannot tell whose access a request carries | [ADR 0046](https://github.com/Breee/z3r0/blob/main/docs/adr/0046-forge-egress-limited-to-the-workspaces-projects.md) | [ADR 0046](https://github.com/Breee/z3r0/blob/main/docs/adr/0046-forge-egress-limited-to-the-workspaces-projects.md) |
| The model service sees every prompt and holds the Copilot connection | a compromised service image can read both. The image is pinned by digest |  | [ADR 0049](https://github.com/Breee/z3r0/blob/main/docs/adr/0049-zero-cp-is-the-one-front-door-one-config-file.md), [ADR 0051](https://github.com/Breee/z3r0/blob/main/docs/adr/0051-opt-in-parts-run-under-docker-until-podman-has-health-checks.md), [ADR 0100](https://github.com/Breee/z3r0/blob/main/docs/adr/0100-the-model-proxy-runs-under-podman-when-docker-is-not-there.md) |
| Your own LiteLLM behind the model service | its key sits in the service's environment. Anyone who may use Docker here can read it | [ADR 0072](https://github.com/Breee/z3r0/blob/main/docs/adr/0072-own-litellm-endpoint-behind-the-model-proxy.md), `tests/attacks/endpoint.sh` | [ADR 0072](https://github.com/Breee/z3r0/blob/main/docs/adr/0072-own-litellm-endpoint-behind-the-model-proxy.md), `tests/attacks/endpoint.sh` |
| GitLab MCP tools only with the model service | without the service the agent has no MCP tool; with it no record is kept per call | [ADR 0055](https://github.com/Breee/z3r0/blob/main/docs/adr/0055-workspace-tools-go-through-the-model-proxy-when-it-is-on.md), [#178](https://github.com/Breee/z3r0/issues/178) | [ADR 0055](https://github.com/Breee/z3r0/blob/main/docs/adr/0055-workspace-tools-go-through-the-model-proxy-when-it-is-on.md), [#178](https://github.com/Breee/z3r0/issues/178) |
>>>>>>> a3f0898 (docs: shorter, cleaner user docs, one place per fact (#569) (#571))

## Identity part

With the identity part on (`sudo zero install --identity`), no GitLab access for git is stored in OpenShell or in the sandbox. `git fetch` and `git push` both go through the gate, and each fetch is logged with the sandbox's identity. Git LFS is not covered. Sandboxes in a VM keep the stored access.

## Further reading

- [Attack paths](../attack-paths/): every path found for an agent to do damage, with its status
- [Architecture](../architecture/): the parts and how they connect
