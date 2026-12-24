# GitLab tools

Set the tools in the workspace's `policy:` block in zero's config (`~/.config/zero/config.yaml`):

```yaml
workspaces:
  app:
    policy:
      tools: [get_project, list_branches]
```

`default` stands for the default read tools. A changed list applies at the next `zero up`. An unknown tool name stops zero commands until you fix it. A top-level `tools:` key is refused.
