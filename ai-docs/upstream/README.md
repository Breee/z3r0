# Upstream reports

One file per report: problem, repro, expected vs actual, versions. The caveat (C-number in `ai-docs/caveats.md`) records the current status. When a report is filed, add its link to the file and the caveat, and move it below.

## To report (not filed yet)

| File | Project | What | zero ref |
|---|---|---|---|
| [gitlab-fine-grained-user-boundary-admin.md](gitlab-fine-grained-user-boundary-admin.md) | GitLab | Let the creator of a fine-grained token choose whether it reaches only their own tokens or other users' too, visible in the grant | C70, #236 |
| [openshell-sandbox-update-cli.md](openshell-sandbox-update-cli.md) | OpenShell | CLI command for `SandboxUpdates/UpdateSandbox` (labels, annotations of a stopped sandbox) | #237, ADR 0077 |
| [litellm-ui-signin-from-front-proxy.md](litellm-ui-signin-from-front-proxy.md) | LiteLLM | Sign in to LiteLLM's UI from a front proxy without Enterprise | C59 |

## Filed or tracked elsewhere

Every other file in this folder: see its text and its caveat for the issue or pull request link.
