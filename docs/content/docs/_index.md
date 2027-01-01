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

zero runs a coding agent in a sandbox on your machine. The agent gets a copy of your repositories and short-lived GitLab access for them. Its work leaves the sandbox only as a `git push` to `zero/<workspace>`. You review that branch and open the merge request.

{{< cards >}}
  {{< card link="install" title="Install" subtitle="Tools, the sandbox, and the sign-ins, with checks." >}}
  {{< card link="getting-started" title="Getting started" subtitle="From a fresh install to an agent working on a branch." >}}
  {{< card link="workspace-files" title="Workspace files" subtitle="Where workspaces live and how to edit them." >}}
  {{< card link="commands" title="Commands" subtitle="Every command, its options and the screen keys." >}}
  {{< card link="policy" title="Policy" subtitle="Hosts, capabilities, tools, instructions and models." >}}
  {{< card link="providers" title="Model providers" subtitle="The GitHub Copilot login, or LiteLLM." >}}
  {{< card link="custom-image" title="Custom image" subtitle="Use your own Containerfile or image." >}}
  {{< card link="security" title="Security" subtitle="What the agent can and cannot do." >}}
  {{< card link="architecture" title="Architecture" subtitle="The parts of zero and how they connect." >}}
  {{< card link="https://github.com/Breee/z3r0/blob/main/docs/attack-paths.md" title="Attack paths" subtitle="Every path to damage, with its status." >}}
{{< /cards >}}

## Limits of this version

- Linux on x86_64 with systemd. Container tools: podman, rootless Docker, or the system Docker daemon.
- GitLab only, on gitlab.com or a self-hosted instance.
- Pre-release: no compatibility promise yet.

Design decisions and the target design live in the repository: [ADRs](https://github.com/Breee/z3r0/blob/main/docs/adr/README.md), [architecture documents](https://github.com/Breee/z3r0/blob/main/docs/architecture), and [DEVELOPMENT.md](https://github.com/Breee/z3r0/blob/main/DEVELOPMENT.md) for building and changing zero.
