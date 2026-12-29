# zero

zero runs a coding agent in a sandbox on your machine. The agent works on a copy of your repositories with short-lived GitLab access for those projects. Its only way out is `git push` to `zero/<workspace>`, through a gate that zero runs.

**Quick start** (Linux, after [install](https://breee.github.io/z3r0/docs/install/)):

```sh
cd ~/repos/app
zero -w app workspace create    # workspace "app" with this directory
zero -w app up            # start the sandbox
zero -w app opencode      # the agent, in this terminal
```

`zero help` lists every command. `zero COMMAND --help` shows its options.

## What works today

- **Install:** `make build`, then `sudo install -m 0755 bin/zero bin/zero-cp /usr/local/bin/`, then `sudo zero install --podman` (or `--docker-rootless`, `--docker`) ([install guide](docs/content/docs/install.md)).
- **Workspaces:** `zero -w NAME workspace create [PATH...]`, `zero workspace ls`, and `-w NAME` to pick one (`zero -w app workspace inspect`).
- **Sandbox backends:** `--podman`, `--docker-rootless`, `--docker`, or `--sandbox-backend vm` on `zero up` for a new sandbox.
- **Not yet:**
  - GitLab merge-request gate: #230 (one branch per MR), #189 (`gitlab.mr.create` and `ci.run`)
  - MCP policy: #297 (zero-owned MCP servers per workspace), #178
  - Identity: #179 (identity provider for zero)
  - Kubernetes API: #133 (evaluation of Warden for Kubernetes access, still open)

**Documentation:** https://breee.github.io/z3r0/

- [Getting started](https://breee.github.io/z3r0/docs/getting-started/): requirements, install, first workspace
- [Commands](https://breee.github.io/z3r0/docs/commands/)
- [Architecture](https://breee.github.io/z3r0/docs/architecture/)
- [Security](https://breee.github.io/z3r0/docs/security/) and [attack paths](https://breee.github.io/z3r0/docs/attack-paths/)

For developers: [DEVELOPMENT.md](DEVELOPMENT.md). Design decisions: [docs/adr](docs/adr/README.md).
