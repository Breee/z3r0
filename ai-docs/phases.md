# Phases

The roadmap. Issue lists live on the board, not here: <https://github.com/users/Breee/projects/2> (Phase field). A phase starts only after the previous phase's exit check passes. Leftovers from an exited phase move to the next phase in the same change.

## 1 Usable by outsiders

Goal: groundwork and docs are ready so a stranger can install zero and run an app in a sandbox from the public docs alone. Groundwork list: #417; it includes the first MCP servers (GitLab and read-only Kubernetes, ADR 0098). `sudo zero uninstall` lets a user start again from scratch. Breee has personally reviewed all docs for ease of use.

Exit check: a fresh VM runs `sudo zero install`, `zero -w app up` and `zero doctor` green using only the docs on Pages; `sudo zero uninstall` returns the VM to a clean state; Breee has signed off the docs review.

## 2 Identity & credentials

Goal: no long-lived credential reaches a sandbox; every push is attributable and revocable.

Starts with a decision step. Research and proofs (W1–W5 and the umbrella issue on the board) produce an ADR that picks the credential layer: Warden, or a zero-built broker (OpenBao, or the current glab minting). Only after that ADR is accepted does the build work start.

Exit check: credential-layer ADR accepted; every sandbox has a SPIRE JWT-SVID; per-workspace tokens are minted and revoked by the chosen layer; no long-lived token in a sandbox; revoke stops push within seconds; audit has allowed and refused lines.

## 3 Agent config & MCP

Goal: a workspace can configure an MCP server; repo-supplied MCP config is never trusted.

Exit check: a workspace-configured MCP server works; repo MCP config is ignored; MCP threat rows are tested.

Note: the first MCP servers (GitLab and a read-only Kubernetes server, on three paths: LiteLLM, local zero, agentgateway; ADR 0098) are part of Phase 1 groundwork under #417 (scope approved by the project owner). The rest of this phase (workspace-configured servers, repo MCP config ignored, MCP threat rows tested) stays here.

## 4 Teams

Goal: several people on separate machines share one team config, with an audit trail.

Exit check: two users on separate machines share a team config; `zero trace` answers who/where/when; commits are signed.

## 5 Remote / Kubernetes

Goal: agents run in Kubernetes and change code only through merge requests.

Exit check: a k8s agent pushes an MR with mode C identity; there is no prod mutation path.

## 6 Stronger isolation

Goal: untrusted repos and workloads run in a stronger isolation profile (VM driver).

Exit check: the containment and attack suites pass on the VM driver.

## Track

Upstream issues, caveats and anything not yet assigned to a phase. Moved here from Phase 1: the latest OpenShell via uniget (#247, #248, PR #373) waits for a stable OpenShell release (zero is on 0.1.12 until ai-openshell/openshell install.sh ships a newer one). Not a delivery phase; items move out of Track into a numbered phase when scheduled.

## History

Phase 0 and the early OpenShell evaluation (feature matrix, integration matrix, decisions D01–D12) are recorded in `openshell-feature-matrix.md`, `integration-options-matrix.md` and `decisions.md`.
