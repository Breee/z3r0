# Credentials and sign-in

How zero handles a service credential: the user's sign-in, the per-workspace credential zero mints, and where each secret lives. The rules are ADR 0038 (glab is the login), 0104 (one login and one grant per service) and 0105 (LiteLLM). Invariants: Z-INV-4 (no long-lived credential in the sandbox) and Z-INV-6 (revocation).

## The model

1. **The user signs in once per service.** `zero auth login <service>` (core.Login).
2. **zero mints a narrow credential per workspace on the host.** Short-lived where the service allows, limited to the models, projects or tools the workspace is granted.
3. **The sandbox never gets the real credential** (Z-INV-4). It gets a placeholder or a relay name; zero adds the real token on the way out.
4. **Removal revokes.** `zero rm` and removing a workspace's grant delete the minted credential at the service (Z-INV-6).

## Where the secret lives

- **Default: the OS keyring.** GitLab: glab's keyring (ADR 0038). LiteLLM: `secret-tool` (libsecret), service `zero-litellm`, account = endpoint.
- **Plain text only with `--insecure-storage`**, a 0600 file in zero's state (`litellm/`). It is never a silent fallback: if the keyring is not reachable, the command fails and names the flag.
- **`zero doctor` reports a plain-text sign-in** (GitLab: warn, fix `zero auth login`; LiteLLM: `Plaintext()` in core.Login, see the status note below).
- The token file for a provided token (`--token-file`) must be 0600 and is read once; it is never passed to a sandbox or written to config.

## The two interfaces

- `core.Login` (`internal/core/login.go`): Name, Target, Status, Login, Logout, Plaintext. `zero auth` and `zero doctor` use it. GitLab (`internal/forge/gitlab`) and LiteLLM (`internal/zero/litellm_login.go`) implement it.
- Per-workspace access: `core.ModelProvider` (Grant, Revoke) for models, `core.ToolProvider` (Grant, Revoke) for tools, and `core.ForgeHost` (Mint, Revoke) for GitLab tokens. These are unchanged except where a service needs them (lifetime, cleanup).

## Status: what the code does today

- GitLab: as described above. Keyring through glab; plain-text warning in doctor; Mint and Revoke per workspace exist.
- LiteLLM: sign-in, refresh with rotation, logout and `--insecure-storage` exist (`internal/model/litellmauth`). Per-workspace mint runs in `zero up` and the key is deleted on `zero rm`; a failed delete keeps the key on record and fails `rm`. `zero doctor` checks the external LiteLLM sign-in (`AI model service: sign-in`) and warns on a plaintext sign-in (`PlaintextLogin`).
- A service that only takes a pasted token is not built. The interface allows it through a token file, as in LiteLLM. Each integration is evaluated against the checklist in `.opencode/skills/add-integration/SKILL.md` before anything is built (ADR 0105 has the research table).
