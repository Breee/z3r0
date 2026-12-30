# zero

zero runs a coding agent in a sandbox on your machine. The agent works on a copy of your repositories with short-lived GitLab access for those projects. Its only way out is `git push` to `zero/<workspace>`, through a gate that zero runs.

**Quick start** (Linux, after [install](https://breee.github.io/z3r0/docs/install/)):

```sh
cd ~/repos/app
zero -w app workspace create    # workspace "app" with this directory
zero -w app up                  # start the sandbox
zero -w app opencode            # the agent, in this terminal
```

`zero help` lists every command. `zero COMMAND --help` shows its options.

**Status:** pre-release. Linux only. Not yet: the GitLab merge-request gate (#230, #189), MCP policy (#297, #178), identity (#179), Kubernetes API (#133).

**Documentation:** https://breee.github.io/z3r0/

- [Getting started](https://breee.github.io/z3r0/docs/getting-started/): requirements, install, first workspace
- [Commands](https://breee.github.io/z3r0/docs/commands/)
- [Architecture](https://breee.github.io/z3r0/docs/architecture/)
- [Security](https://breee.github.io/z3r0/docs/security/) and [attack paths](https://breee.github.io/z3r0/docs/attack-paths/)

For developers: [DEVELOPMENT.md](DEVELOPMENT.md). Design decisions: [docs/adr](docs/adr/README.md).
