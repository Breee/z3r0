# 0079 — Cobra for the command line

Status: proposed (2026-12-16, #243)

## Context

`cmd/zero` parses its own arguments: an `argSpecs` table with flags and values, `checkArgs`, `helpWanted`, `commandHelp`, the usage text and a hand-written bash completion. Each new command or help rule adds code in several places. Viper was also considered; it is not needed, because zero writes its YAML config (`ctx new`, `ctx rename`), and Viper rewrites files and loses comments and key order.

## Decision

Proposed: the command line uses `github.com/spf13/cobra` (the library behind `gh`, `kubectl`, `docker`). Viper is not used. `internal/` does not change.

Cobra gives: flag parsing and errors, `--help` and `-h` per command, completion for bash, zsh and fish, and subcommands (`ctx`).

zero keeps its rules on top of Cobra:
- `copilot`, `claude` and `run` pass their later arguments on (`DisableFlagParsing`); `--help` as their first argument still prints zero's help.
- Wrong option: exit 2, and the error ends with `see: zero CMD --help`.
- `pause` stays an alias of `down`.

## Evidence

`pocs/51-cobra-cli/` (README with results). Checked: `up --help`, `up --nope`, `copilot -p --help`, `ctx rename`. Open: the first-argument `--help` rule for copilot, completion, and the overview text.

## Consequences

One dependency added (cobra and pflag). The argument table and its helpers are removed; the tests in `cmd/zero` are rewritten. The usage text and error wording change where Cobra's wording differs; the user guide quotes are updated from a run.
