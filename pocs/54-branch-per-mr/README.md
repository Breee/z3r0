# PoC 54: one branch per merge request, zero/<topic> (ADR 0085, #230)

## Question

Can a sandbox create a free `zero/<topic>` and update only the branches its workspace created, with the refusals (foreign branch, unrecorded branch, second path segment, delete, tag) enforced on GitLab?

## How it runs

`run.sh` pushes with real `git` to `https://gitlab.localhost/root/poc230-branches.git` (a throwaway private project). Each push is first decided by `gate.CheckRefs` (the same function the push gate calls, via `check/`) with the ownership record; only an allowed push is sent. A refused push is never sent to the forge.

```
TOKEN_FILE=/path/to/token pocs/54-branch-per-mr/run.sh
```

The token needs `api` and `write_repository` on the project. It is read from the file, never printed.

## Result (gitlab.localhost, GitLab CE, 13 checks)

See the PROOF comment on #230. Summary: create and own update pass; a foreign update, a create over a foreign topic, an update of a branch with no record, a second path segment, an uppercase topic, delete, tag and main are refused; the forge state matches the rule.

## Not covered

- The live zero-cp gate (`zero up` in a sandbox) is not driven: a zero-cp owned by another process already listens on 127.0.0.1:18095. The decision is the same function, not the HTTP path.
- The forge side of a refused push is not exercised: the gate refuses before the forge sees it.
- Forced update of an own branch (ADR 0030 accepted gap) is not tested.
