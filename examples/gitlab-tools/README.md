# GitLab tools

Set the tools in the workspace's `policy:` block in zero's config (`~/.config/zero/config.yaml`):

```yaml
workspaces:
  app:
    policy:
      tools: [get_project, list_branches]
```

`default` stands for the default read tools. A changed list applies at the next `zero up`. An unknown tool name stops zero commands until you fix it. A top-level `tools:` key is refused.

## The GitLab token

The GitLab MCP server needs a token. Keep the command that prints it in your own file, never in the team config (ADR 0099):

```sh
zero config set --global mcp_tokens.gitlab "pass show GITLAB_MCP_TOKEN"
zero config list --global   # prints mcp_tokens.gitlab  set, never the command
```

The command runs on your machine at each request, with no shell, so a rotated token needs no restart. The file is `~/.local/state/zero/local.yaml`. If the team config has an `mcp_tokens:` block, zero refuses it and says where to move it.
