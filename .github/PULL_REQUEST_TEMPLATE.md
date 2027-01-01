## EXAMPLES

<!-- First section. Paste the commands you ran and up to 5 decisive lines of real output, cuts marked …. -->

```sh
# command
# output
```

## Summary

<!-- What changes, and why. One change per PR. -->

## Linked issue

Closes #

<!-- The issue states GOOD and DONE. This PR must not close an issue without PROOF and REVIEW (see AGENTS.md). -->

## How to test

<!-- 2-4 short steps a reviewer can run. -->

1.

## Tests run

- [ ] `make build`
- [ ] `make test`
- [ ] `hugo --source docs --panicOnWarning` (if docs changed)
- [ ] Live checks from `DEVELOPMENT.md` section 4.3 (if needed), output in the issue

## Checklist

- [ ] One change, one issue.
- [ ] No real host names, URLs, user names, project IDs or tokens (placeholders only).
- [ ] Commit messages are `<what> (#N)`.
- [ ] Docs that change with the code are updated (`DEVELOPMENT.md` section 8).
- [ ] I have not triggered CI; a maintainer decides when it runs.
