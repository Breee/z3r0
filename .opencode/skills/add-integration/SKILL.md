---
name: add-integration
description: Use before adding a new service to zero (a forge, observability, cluster, model, tool (MCP) or skill provider, e.g. GitLab, GitHub, Grafana, Kubernetes, LiteLLM). A checklist of every step and question: sign-in, minting, secret storage, the outside path, capabilities, egress, interfaces, config, doctor, cleanup, tests, docs, and when to ask the owner.
---

# Add an integration

Read first: `docs/architecture/credentials-and-login.md` (the model), `docs/adr/0104-*` (one login and one grant per service), `docs/adr/0105-*` (LiteLLM, the storage decision, and the five-service research table), and issue #491 (the umbrella). Follow the research-first rule in `AGENTS.md`: research, then a PoC in `pocs/NN-name/`, then build. No hacks: if a limit looks like a bug, write it down and stop (AGENTS.md).

## 1. Research (sources in the issue)

Read the service's official docs for each question below and link the page. Evaluate each role the service has (models, MCP, skills) on its own. Do not write how the integration will work before the PoC. Mark any answer you could not verify as unverified. Do not guess a minting API.

## 2. Sign-in: how does the user sign in, and headless?

- Which methods does the service offer: web OAuth or PKCE, device flow, a pasted API token, SSO only?
- Does it work on a headless host (no browser, no keyring)? If not, say so and name the token-file path.
- Can an SSO-only account get an API token at all? If not, an admin-made token is needed, and the user must know that.

Implement `core.Login` (Status, Login, Logout, Plaintext). Keyring by default; `--insecure-storage` for plain text. Never a silent fallback.

## 3. Minting: what can zero mint for a workspace?

- What can be minted per workspace (token, service account, key)? Its scope, its lifetime, and whether it can be revoked by ID.
- Who may mint: the signed-in user's rights only, or an admin role? Write the role down.
- What happens if the service cannot mint? Refuse with a clear error that names the role or the command that fixes it. Never hand the user's own credential to a sandbox.

## 4. Where the secret lives

Keyring (default) or a 0600 file (explicit flag). The secret never goes into team config, the repo, argv or logs. Name the stored value and the account name.

## 5. The outside path (Z-INV table, ADR 0105)

zero adds the credential on the way out, from the host. Fill in the table for the integration: invariant, holds / weaker / lost, evidence. Z-INV-1: endpoint and key command not settable by the repo or the sandbox; https only; no redirect carries the credential. Z-INV-2: the sandbox reaches only the routes it is granted. Z-INV-3: say what attribution is lost if the credential is shared. Z-INV-4: the sandbox never sees the real value. Z-INV-6: revocation works without the laptop.

## 6. Capabilities and read-only default

Which capabilities exist, and which are on by default? Read-only is the default. A write capability needs an explicit grant and a test that refuses without it.

## 7. Egress

Which hosts and paths may the sandbox reach? Name them. Anything else is denied. Test the denied cases, including encoded slashes.

## 8. Which core interfaces to implement

Login (step 2) always, shared by every role the service has (one sign-in per service). Then only what the role needs: `ModelProvider`, `ToolProvider`, `SkillProvider`, `ForgeHost`. Do not add methods the integration does not use. No speculative methods. Check the fit against ADR 0105's research table; a service that does not fit an interface is an open question for the owner, not a new method.

## 9. Config keys

Team config: the endpoint or host, the type, the roles. Personal config: the login method and machine-local detail (ADR 0099). No token in either file.

## 10. Doctor checks

Signed in? Reachable? Plain-text sign-in reported? Role or permission enough for minting? Each failing check names the command that fixes it (G7).

## 11. Cleanup and leftovers

On `zero rm` and on removing the workspace's grant: revoke or delete the minted credential at the service. Say what is left if the service is down, and make `zero doctor` report it.

## 12. Fake, tests, live proof

- A fake of the service for unit tests (`internal/.../fake`), and a conformance test if the interface has one (DEVELOPMENT.md section 4.3).
- Negative tests: a refused scope, a refused redirect, a refused plain-text fallback, cleanup on removal.
- Live proof: run the built binary against a real instance in a disposable VM (AGENTS.md). Quote the output in the issue. Not on the laptop.

## 13. Docs

`docs/content/docs/commands.md` (commands and flags), `docs/content/docs/install.md` (the sign-in step), `docs/architecture/credentials-and-login.md` only if the model changes, an ADR if a decision changes (`docs/adr/`), and `DEVELOPMENT.md` section 8.

## When to ask the owner

Ask only when:

- there is no precedent in the repo or in an ADR for the step;
- the step weakens a Z-INV invariant;
- the step destroys something (data, a user's token, a remote resource).

Otherwise follow the pattern the repo already uses, and report the choice in the PR.
