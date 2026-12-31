---
name: architecture
description: Use before designing or changing how zero uses an outside tool (opencode, OpenShell, LiteLLM, glab, gh, Warden, SPIRE, MCP servers). Research what the tool already does, pass it through, keep the smallest design.
---

# Architecture

Read first: `DEVELOPMENT.md` section 2 (architecture) and the principles P1–P5 in `AGENTS.md`.

## Before the design

1. Name the tool and the version in use (`<tool> --version`). Read its docs for the feature you need, not only its help output.
2. Search for prior art: the tool's own config, its built-in features, existing projects and issues that solve the same thing. Write the links in the issue.
3. Check `ai-docs/caveats.md` and `ai-docs/upstream/` for known limits.
4. Mark every claim as `tested` (you ran it, quote the output) or `read` (from docs or source, not run).

## The design

- Reuse or pass through. Never re-model another tool's config in zero's own format.
- Smallest design. One path. A second path or interface needs a concrete reason that exists today, written in the issue or an ADR.
- Design for future providers without building them. Leave a seam only where one is named; do not add an interface for one implementation.
- Do not turn a limit of the owner's local setup into a rule for everyone. Write it as a config or a note for that setup.
- Force nothing on all providers for one provider's problem. A workaround for one host stays with that host.
- No hacks around a limit. Stop and follow `AGENTS.md` (hard rule: never hack around limitations).

## Output

A short section in the issue or ADR: options considered (with links), the chosen path, what was `tested`, what was `read`, and what is left out on purpose.

Decisions go to `docs/adr/` first (`DEVELOPMENT.md` 7.3).
