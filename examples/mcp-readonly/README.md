---
title: "Read-only MCP servers"
description: "Grant read-only GitLab and Kubernetes MCP servers through zero's relay."
---

# Read-only MCP servers

Copy [`config.yaml`](config.yaml) into `~/.config/zero/config.yaml` under `workspaces:`. It grants two servers, each with only read tools:

```yaml
workspaces:
  app:
    directories: [~/src/app]
    policy:
      mcp_servers:
        - name: gitlab
          url: https://gitlab.example.com/api/v4/mcp
          token_env: GITLAB_MCP_TOKEN
          tools: [get_project]
        - name: kube-readonly
          url: http://127.0.0.1:18093/mcp
          token_env: KUBE_TOKEN
          tools: [pods_get, pods_list_in_namespace]
```

Replace `gitlab.example.com` with your GitLab host. Change `directories:` to your checkout.

- `url`: `https`, or `http` to `127.0.0.1` or `localhost` only.
- `token_env`: required by the config, even when a token command is set. The relay reads the variable named here only when no command is set.
- The token belongs in your own file, never in this config. Set it with a command that prints it:

  ```sh
  zero config set --global mcp_tokens.gitlab "pass show GITLAB_MCP_TOKEN"
  zero config list --global   # prints: mcp_tokens.gitlab  set
  ```

  The name after `mcp_tokens.` is the server's `name:`. Use `mcp_tokens.kube-readonly` for the Kubernetes server.

`zero up` asks before it grants a new server; `zero up --approve` answers yes. A tool that is not listed is refused with HTTP 403. The full rules are in [Policy: MCP servers through the relay](../../docs/content/docs/policy.md#mcp-servers-through-the-relay). The Kubernetes server's setup is in the same page, and its limits in [Security](../../docs/content/docs/security.md#kubernetes-mcp-through-the-relay).

The Kubernetes server itself must be read-only (ADR 0098); the relay grants tools, it does not make a server read-only.
