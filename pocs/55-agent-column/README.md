# PoC 55: which agent runs in a sandbox (#393)

## Question

Can zero name the agent running in a sandbox (opencode or VS Code) by reading `/proc` over the sandbox's ssh, without `ps` in the image and without changing the sandbox?

## How it runs

`run.sh` starts a throwaway alpine container, runs a fake `opencode` process (a copy of `sleep` at `/tmp/opencode`), and scans `/proc/*/cmdline` with the same script the agent check uses (`agentScript` in `internal/zero/usage.go`). It needs an isolated HOME and XDG_RUNTIME_DIR.

## Result

Not run to a result on this machine. A first attempt used the laptop's real HOME and XDG_RUNTIME_DIR for rootless podman, which is not allowed for a test; the run was stopped and the output is not recorded here. Re-run in an isolated HOME (or on the dev VM once its owner allows it) before the PR is merged.

The check that the parser is right is in `internal/zero/usage_test.go` (`TestAgentOf`): fixed command-line text for opencode, VS Code (node under `.vscode-server`), both, a name in an argument, and control bytes.

## Not covered

- A live OpenShell sandbox: the agent scan runs over the sandbox's ssh config, which is only in a live run.
- VS Code's server process name on a real VS Code remote: `node` under `/.vscode-server/` is the assumption; check on a VM.
