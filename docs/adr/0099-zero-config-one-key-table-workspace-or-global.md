---
status: accepted
date: 2026-12-29
deciders: Breee
requirements: [P4, P5, P2, G7, G8]
---

# 0099. zero config: one key table, workspace or --global, one namespace

## Context and Problem Statement

zero's settings live in one file, `~/.config/zero/config.yaml`, and in its drop-in files. Some keys sit under `workspaces.<name>.policy` (policy), some at the top of a workspace (`model`, `sandbox_backend`, `image`), some at the top of the file (`providers`, `provider_keys`, `parts.models`). Until now `zero config set` changed only two policy lists. A user has to know the file's layout to change anything else, and the verbs that exist for one key do not exist for the others (#404).

## Decision Drivers

* P4: a user changes a setting with a command, not by editing a file.
* P5: one concept per word: a key is a key, whether it is in policy or not.
* P2: one way to do a thing. One table of keys drives every verb.
* G8: a change to the policy needs the same review as before (merge request for the team config).

## Considered Options

1. A verb per key (`zero policy set`, `zero model set`, ...).
2. One `zero config` with the keys of the file, and the file layout as the key name (`policy.network.allow`).
3. One `zero config` with one key namespace, the keys named as the user thinks of them, and the file layout hidden.

## Decision Outcome

Option 3. `zero config` has the verbs `list`, `get`, `set`, `unset`, `add`, `remove`, `edit` and `check`. `check` loads the whole config as `zero up` does and prints `config ok`, or the reason with exit 1. A key is named as the user knows it: `network.allow`, `capabilities`, `tools`, `instructions`, `skills`, `model`, `sandbox_backend`, `image` for a workspace; `providers`, `provider_keys.<provider>`, `parts.models` with `--global`. Where a key sits in the file is the table's business, not the user's: `policy.` for the policy keys, the top of the file for `model`, `sandbox_backend` and `image`.

The table in `internal/zero/configkeys.go` is the only list of keys. Each entry has its level (workspace or global), whether it is a list (`add`, `remove`) or a single value (`set`, `unset`), and its path in the file. Every verb reads that table.

Rules:

* The level is explicit. A workspace key without `--global` acts on the workspace (`-w NAME`, or the directory's workspace). A global key needs `--global`. A key at the wrong level is refused and the refusal names the right command.
* An unknown key is refused and the nearest known key is named (for example `network.alow` → `network.allow`).
* `add` and `remove` work on lists only; a single value is set with `set` and cleared with `unset`.
* `build` and `endpoints` are not keys of the table: they change with `edit`, which opens the file in `$EDITOR`. The edited copy is kept only when the config loads.
* With several workspaces in a directory, a read uses the workspace the directory is in and prints its name; a write asks at a terminal and, without one, is refused naming `-w`. The answer is not remembered.
* A team change (`config.yaml`, drop-in files and every global key) goes to the team config as a merge request, as ADR 0089 decides. A machine-local workspace (`local.yaml`) is written at once; a change that the config then refuses is rolled back.
* Every change is checked by the same full config load as `zero up`, before anything is written or sent.

## Consequences

* A user learns one command and one set of key names. `zero config list -o json` prints the effective settings for scripts.
* `provider_keys.<provider>` is a command that runs on this machine. It is personal: it lives in `local.yaml` (state dir, never the team repo). A team `config.yaml` or drop-in that carries `provider_keys` is refused by the config load. `get` and `list` never print the command; they show `set`. Only providers that take a key (`openai`, `anthropic`, `openrouter`) are accepted, and an empty command is refused (ADR 0056). This changes the earlier layout: a team `provider_keys` no longer loads (breaking, by design).
* Widening (`config set`/`add` of `capabilities` or `network.allow`) is not asked at the moment of the change. The next `zero up` asks: a widened policy stops in `needs_confirmation` (ADR 0096), the lines that widen are shown, and No is the default (no answer, or no answer in 5 minutes, is no). `tools` is not part of the approved policy yet, so a widened tool is not asked at `up`; this is a known gap, not a silent yes.
* `image:` is used as given, resolved to a digest, with no approval (unlike `build:`, which is approved by hash). A team change to `image` is therefore not checked by the user at `up`. Not changed here; a follow-up decides its approval.
* `edit` works on a copy: the copy replaces the real file only after the whole config loads; the old bytes come back when it does not. Writes are atomic (temp file and rename) and keep the file mode. A rollback that cannot write is reported with the file to fix by hand; zero never says "not changed" when the file may be left changed.
* `zero config set KEY` with no value is an error (usage). Use `unset` to clear a key.
* `zero config set` with a list key replaces the list, as it did for `capabilities` and `network.allow`; `add` and `remove` change one item.
* `zero config set WORKSPACE KEY VALUE...` (the earlier form) is removed. There are no aliases (P2).
* The team path needs a GitLab origin and a login, as before (ADR 0089). It is tested with a fake `glab` and a local bare repo; a live merge request is not part of the tests.

## Links

* #404 (design "zero config"), ADR 0089 (team config as a git repo), ADR 0097 (command layout), ADR 0056 (provider keys), ADR 0082 (policy in the workspace config).
