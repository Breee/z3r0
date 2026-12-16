# PoC 50 — glab's host in the sandbox (#239)

Question: which environment lets glab in a sandbox reach the workspace's GitLab
without the agent naming the host, in both checkout shapes zero makes?

- token mode: `origin` = `https://<host>/<path>.git`, pushurl = push gate
- grant mode (`forgeGrant`): `origin` = push gate `http://host.openshell.internal:18095/s/<key>/<path>.git`

Sources: https://docs.gitlab.com/cli/configuration/#environment-variables
(`GITLAB_HOST`, `GITLAB_REPO`, `GLAB_CHECK_UPDATE`; a `GITLAB_TOKEN` "is sent
only to the host named by `GITLAB_HOST` … or `GITLAB_REPO`").

Run: `./run.sh` (glab logged in to gitlab.com on the host; public project only).

## Result (glab 1.131.0, 2026-12-16)

| # | case | result |
|---|---|---|
| 1 | origin = gate | error: no remote points to a known GitLab host |
| 2 | origin = gate, `GITLAB_HOST` | same error: `GITLAB_HOST` alone does not help |
| 3 | origin = gate, `GITLAB_HOST` + `GITLAB_REPO` | works |
| 4 | no repo, `GITLAB_HOST`, `-R path` | works |
| 5 | checkout of another project, `GITLAB_REPO` = first project | **lists the first project's MRs**: `GITLAB_REPO` wins over the checkout's remote |
| 6 | origin = gate + second remote `gitlab` = forge URL, push URL `no-push` | works, per checkout |

Conclusions:
- `GITLAB_HOST` + `GLAB_CHECK_UPDATE=false` fix the "outside a repo" case and the update-check noise.
- In grant mode glab cannot read the gate remote. `GITLAB_REPO` fixes it only for a
  one-project workspace; with several projects it silently points glab at the wrong one (5).
- A fetch-only remote with the forge URL in each checkout fixes it per project (6);
  pushes to it are refused anyway by the forge egress rules (receive-pack denied).
  This changes the checkout zero makes: a decision (ADR) before building it.
