# Security policy

zero runs AI coding agents in sandboxes and controls what they can reach. A flaw in that control is a security issue, so please report it privately.

## Reporting a vulnerability

Use GitHub private vulnerability reporting: open the repository's **Security** tab and choose **Report a vulnerability**. Do not open a public issue or pull request for a vulnerability.

Include:

- the zero version or commit (`bin/zero version`, or the commit hash);
- the steps to reproduce, and the expected and actual result;
- the impact you see (for example: the agent reaching a host file, a secret leaving the sandbox, a push outside `zero/<workspace>`);
- whether the issue depends on an upstream tool (OpenShell, Podman, Docker, `glab`, GitLab).

Do not include real secrets, tokens or internal host names in the report. Use placeholders.

## Supported versions

zero is pre-release. Only the latest commit on `main` receives security fixes. Older commits and forks are not supported.

## Scope

In scope:

- the sandbox boundary: the agent escaping its sandbox, reaching the host's files or container tool, or running as root;
- secrets: a real credential reaching the sandbox, a file, a log line or a command line;
- the push gate (`zero-cp`): pushes outside the session branch, or push options that bypass it;
- the model proxy and the GitLab access tokens;
- the installer (`zero install`) and the service it writes.

Out of scope:

- vulnerabilities in OpenShell, Podman, Docker, `glab`, GitLab or LiteLLM themselves. Report those upstream. If zero is affected by one, report that part to us too.
- the attack paths documented in [docs/attack-paths.md](docs/attack-paths.md) that are listed as accepted limits, unless you show they are worse than documented;
- denial of service on your own machine by an agent you chose to run.

## Response

We will acknowledge a report and agree on a fix and a disclosure date with you. No response time is promised yet. We credit reporters who want to be named.
