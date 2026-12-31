# zero

zero runs a coding agent in a sandbox on your machine. The agent works on a copy of your repositories with short-lived GitLab access for those projects. Its only way out is `git push` to `zero/<workspace>`, through a gate that zero runs.

Quick start (Linux, after [install](https://breee.github.io/z3r0/docs/install/)):

```sh
cd ~/repos/app
zero workspace create app       # workspace "app" with this directory
zero -w app up                  # start the sandbox
zero -w app opencode            # the agent, in this terminal
```

`zero help` lists every command. `zero COMMAND --help` shows its options.

**Status:** pre-release, Linux only. Not yet: the GitLab merge-request gate (#230, #189), MCP policy (#297, #178), identity (#179), Kubernetes API (#133).

**Documentation:** https://breee.github.io/z3r0/

- [Install](https://breee.github.io/z3r0/docs/install/) and [Getting started](https://breee.github.io/z3r0/docs/getting-started/)
- [Commands](https://breee.github.io/z3r0/docs/commands/) and [Policy](https://breee.github.io/z3r0/docs/policy/)
- [Security](https://breee.github.io/z3r0/docs/security/) and [Architecture](https://breee.github.io/z3r0/docs/architecture/)

For developers: [DEVELOPMENT.md](DEVELOPMENT.md). Design decisions: [docs/adr](docs/adr/README.md).
