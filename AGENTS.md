# Agent instructions

Commits: author and committer are the repository owner (the git config of the machine's owner, Julian Wachter <julian@corewire.de>). No other names, no Co-authored-by or Signed-off-by lines. This also applies to branches, squash merges (check the message before merging) and subagents. Never merge through the REST API or the web UI: merge locally with git (a squash commit made as the owner, message ending "(#PR)"), push it, then close the PR if GitHub does not mark it merged.
