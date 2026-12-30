---
title: "GitLab tools"
description: "Choose the GitLab MCP tools of a workspace."
---

# GitLab tools

Copy [`config.yaml`](config.yaml) into `~/.config/zero/config.yaml` under `workspaces:`. It sets the tools of one workspace:

```yaml
workspaces:
  app:
    directories: [~/src/app]
    policy:
      tools: [get_project, list_branches]
```

Use `tools: [default]` for the 15 default read tools. A changed list applies at the next `zero up`. An unknown tool name stops every zero command until you fix it. The tool list lives in `policy:`; a top-level `tools:` key is refused.

`zero config check` names an unknown tool and lists the valid names.
