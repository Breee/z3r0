# 51 — Cobra for the zero command line

Question: can `cmd/zero` use `github.com/spf13/cobra` (v1.10.2) and drop its hand-written argument table, help and completion, without changing what the user sees?

Run (from this directory, module set up with `go mod init` and `go get github.com/spf13/cobra@v1.10.2`):

```sh
go build -o /tmp/opencode/z . && /tmp/opencode/z up --help
/tmp/opencode/z up --nope; echo "exit $?"
/tmp/opencode/z copilot -p --help
/tmp/opencode/z ctx rename a b
/tmp/opencode/z ctx rename a; echo "exit $?"
```

Result (run 2026-12-16):

- `up --help`: usage, flags with descriptions, `-c, --context` as global flag. Works.
- `up --nope`: `Error: unknown flag: --nope`, exit 2. Works (zero wants the hint `see: zero up --help` added; a small wrapper).
- `copilot -p --help`: `--help` is passed on to the tool (`DisableFlagParsing`). Works as intended.
- `copilot --help` (first argument): also passed on, so zero's own help is lost. zero today prints its help here. Needs a rule in the switch: if the first argument is `--help`/`-h`, print the command's help.
- `ctx rename a b`: works; `ctx rename a` gives exit 2 with the count error.

Not checked yet: bash completion from cobra, the `pause` alias, the usage overview text (`zero help`), the TUI calls to `zero -c NAME down`.
