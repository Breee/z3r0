---
status: proposed
date: 2026-12-26
deciders: bree
requirements: []
---

# 0088. The forge sits behind one interface; GitHub uses a GitHub App installation token

## Context and Problem Statement

zero supports GitLab. #186 adds GitHub. Two things must be decided before the build: how a forge plugs in (one interface, with per-forge permission names, `docs/spec/interfaces.md` section 6), and which credential zero gives the sandbox on GitHub. Research in `docs/research/github-forge.md` shows that only a GitHub App installation token can be narrowed per repository and per permission without a human's personal token. The capability names in `internal/policy` are GitLab-specific (`gitlab.mr.read`).

## Decision Drivers

* Z-INV: the agent never holds a credential that can do more than its workspace needs.
* Forge-neutral core: `git.read`, `git.commit`, `git.push` are the same for every forge (interfaces.md section 6).
* Fine-grained PATs cannot be created through the API and are tied to a person; installation tokens last one hour.
* Existing code: `internal/forge/github/github.go` already holds the `Caps` map; `core.ForgeHost` is the interim interface.

## Considered Options

* A: one `Forge` interface; each forge lists its own permission names; GitHub uses an App installation token.
* B: one interface, GitHub uses a fine-grained PAT given by the user.
* C: one interface, GitHub uses the `gh` CLI's OAuth token.
* D: separate code paths per forge, no shared interface.

## Decision Outcome

Chosen option: "A", because it is the only option where zero can narrow the token to one repository and to the permissions of one capability set, and it keeps the core free of forge-specific names.

Concretely:

1. The forge is one interface (`Forge`, target in interfaces.md 2.2; `core.ForgeHost` until then). Forge-specific code lives in `internal/forge/<name>/`.
2. Capability names are namespaced per forge: GitLab `gitlab.issue.read`, `gitlab.mr.read`, `gitlab.pipeline.read`; GitHub `github.issue.read`, `github.pr.read`, `github.pr.create`, `github.actions.read`. Shared names: `git.read`, `git.commit`, `git.push`, `ci.run`.
3. GitHub token: a GitHub App owned by the user, installed on the workspace's repositories ("Only select repositories"). zero mints an installation token with `repository_ids` of the workspace repo and only the `permissions` its capabilities map to (table in `internal/forge/github/github.go`). Lifetime one hour. Revoked when the sandbox stops.
4. Branch rules are enforced by zero's push gate and by a repository ruleset on the default branch (`~DEFAULT_BRANCH`, `non_fast_forward`, `deletion`, no bypass for the app). zero does not rely on the ruleset alone.
5. A policy naming a capability its forge does not offer is refused (interfaces.md section 6, item 3).

### Consequences

* (+) Narrowest token available; expires in an hour; per-repository.
* (+) Core stays forge-neutral; each forge lists its names.
* (-) Setup needs a user-owned GitHub App (browser, manifest flow; PoC 33 `setup.sh`).
* (-) Installation tokens are a new format (`ghs_`, from 2026-04-27); code must not assume 40 characters.
* (-) Fine-grained PATs cannot be narrowed by zero; they are not supported as the primary path.
* (~) `DefaultCaps` still names `gitlab.*` only; the GitHub workspace needs `github.*` names in its policy (follow-up build).
* (~) The `workflows: write` permission is needed for pushes that change `.github/workflows/`. Left out by default; enabling it is a policy widening that asks the user.

## Confirmation

* `docs/research/github-forge.md` lists the sources for each claim.
* Unit test `internal/forge/github/github_test.go` checks the `Caps` map (already present).
* PoC 33 (`pocs/33-github-forge/run.sh`) is the live check: push to the agent branch succeeds, push to the default branch is refused, an installation token for one repo cannot read another. **NOT RUN** until the user provides a GitHub account and a throwaway repository.
* `make adr-check` passes.
