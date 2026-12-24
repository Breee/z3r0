# Contributing to zero

Thank you for helping. This page is the short path to a pull request. The full guide for people and agents is [DEVELOPMENT.md](DEVELOPMENT.md); the rules for coding agents are in [AGENTS.md](AGENTS.md). Where this page and those two differ, they win.

## Build and test

Requirements: Go (the version in `go.mod`). Live checks need more; see `DEVELOPMENT.md` section 4.1.

```sh
make build     # builds bin/zero and bin/zero-cp
make test      # gofmt check, go vet ./..., go test ./...
go vet ./...   # also run by make test
```

For docs (the Hugo site in `docs/`), install Hugo extended and run:

```sh
hugo --source docs --panicOnWarning   # must print no warning
hugo server --source docs             # preview at http://localhost:1313/z3r0/
```

Unit tests need only Go. Live checks against a running sandbox are described in `DEVELOPMENT.md` section 4.3.

## Before you start

- Find or open an issue. Every change has one. It states GOOD (the target) and DONE (checkable exit criteria).
- Changes to a decision need an ADR in `docs/adr/` first.
- Do not publish real host names, URLs, user names, project IDs or tokens. Use placeholders such as `gitlab.example.com` (see `AGENTS.md`).
- Report security issues privately, not in a PR or issue. See [SECURITY.md](SECURITY.md).

## Pull request rules

1. **EXAMPLES section first.** The first section of the PR description shows the commands you ran and their real, unedited output. Paste what the tool printed, not a summary. A PR without it is not reviewed.
2. **One change per PR.** One issue, one purpose. Split refactors, docs and behaviour changes into separate PRs.
3. **Tests.** Behaviour changes come with a test that fails without the change. Run `make test` and say so in the PR.
4. **Commit messages** use `<what> (#N)`, where N is the issue number.
5. **No CI run without maintainer approval.** Do not re-run or trigger workflows yourself. A maintainer decides when CI runs.
6. **Maintainers merge.** Contributors do not merge their own PRs, and a PR is not merged by its author.

The PR template (`.github/PULL_REQUEST_TEMPLATE.md`) lists these points; fill it in completely.
