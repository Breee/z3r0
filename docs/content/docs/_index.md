---
title: Documentation
weight: 1
cascade:
  - target:
      path: "/docs/*"
    sidebar:
      open: true
description: User documentation for zero, the local version.
---

zero runs a coding agent in a sandbox on your machine. The agent gets a copy of your repositories, short-lived GitLab access for these projects only, and network access to the hosts the rules list. Work leaves the sandbox in one way: `git push` to the branch `zero/<workspace>`. You review that branch and open the merge request.

## Pages

{{< cards >}}
  {{< card link="start-here" title="Start here" subtitle="The smallest working setup: one sandbox with opencode." >}}
  {{< card link="install" title="Install" subtitle="Tools, sandbox provider and sign-ins, with checks." >}}
  {{< card link="setup" title="Setup" subtitle="Install every dependency in order, with one command or by hand." >}}
  {{< card link="getting-started" title="Getting started" subtitle="Install zero and start the first workspace." >}}
  {{< card link="workspace-files" title="Workspace files" subtitle="Where workspaces live, and how to edit them by hand." >}}
  {{< card link="policy" title="Policy" subtitle="Hosts, capabilities and tools of a workspace." >}}
  {{< card link="commands" title="Commands" subtitle="Every command, with the screen's keys." >}}
  {{< card link="providers" title="Model providers" subtitle="Where the model login lives, with and without the AI model service." >}}
  {{< card link="security" title="Security" subtitle="What the agent can and cannot do, and what is still open." >}}
  {{< card link="architecture" title="Architecture" subtitle="The parts of zero and how they connect." >}}
  {{< card link="attack-paths" title="Attack paths" subtitle="Every path found for an agent to do damage, with its status." >}}
{{< /cards >}}

## Reference

These documents are for people who work on zero. They live in the repository:

- [Decisions (ADR)](https://github.com/Breee/z3r0/blob/main/docs/adr/README.md)
- [Architecture documents (target design)](https://github.com/Breee/z3r0/blob/main/docs/architecture)
- [Workspace specification](https://github.com/Breee/z3r0/blob/main/docs/spec/workspaces.md)
- [Roadmap](https://github.com/Breee/z3r0/blob/main/docs/roadmap.md)
- [DEVELOPMENT.md](https://github.com/Breee/z3r0/blob/main/DEVELOPMENT.md): building, testing and the code rules

## Limits of this version

- Linux on x86_64 with systemd. Container tools: podman, rootless Docker, or the system Docker daemon when asked for.
- GitLab only (gitlab.com or a self-hosted instance).
- The model comes from the GitHub Copilot login of opencode on your host, or from the AI model service.
