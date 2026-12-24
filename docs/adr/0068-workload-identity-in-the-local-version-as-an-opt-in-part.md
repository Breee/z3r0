---
status: accepted
date: 2026-11-29
deciders: bree
requirements: [Z-INV-1, Z-INV-3, Z-INV-4, Z-INV-6]
---

# 0068 — Workload identity in the local version: SPIRE as an opt-in part, for credentials, requests and commits

## Context

The architecture makes identity the first primitive: every sandbox gets a SPIFFE identity, credentials are granted per request from it, no bearer-only secret, every decision and every agent commit names the identity (§3, §22.9, §27, Z-RULE-26). ADR 0025 puts SPIRE on the laptop in basic mode; §28.5 said the laptop has only a "local session". The built local version follows §28.5: keys stored in OpenShell's provider store (ADR 0055), and ADR 0066 proposed one more such key for tools.

Why identity is wanted: it is what credentials and access are minted from, and it is what lets a commit and a request be followed back to the sandbox they came from.

What stood against SPIRE locally was cost, not design: the upstream demo's agent stops after about two hours (join token, C49, MG11), and on podman nobody registers a sandbox.

PoC 40 (#196, 27 checks pass, SPIRE 1.12.4, OpenShell 0.1.8 and 0.1.10 images, podman):

- The SPIRE agent attests with a certificate from a local CA (`x509pop`), not a join token. It renews past its lifetime, survives a restart, and attests again after losing its data. A certificate from another CA is refused.
- The script registers one entry per sandbox and removes it; a sandbox without an entry has no identity, and a removed entry ends access within the token lifetime (60 s). Another sandbox is not affected.
- The supervisor holds the identity; the agent sees neither the token nor the socket.
- A commit is signed outside the sandbox: git in the sandbox hands the payload to zero-cp, which signs with an SSH key that exists for the session and writes down payload hash and SPIFFE ID. GitLab shows the commit as verified once the key is in the human's account with usage `signing`; it stays verified after the key is deleted. A commit the agent signs with its own key is not verified.
- GitLab.com does not show X.509 signatures as verified, so the SVID itself cannot sign there. SSH is the format.

## Decision

1. **Identity is an opt-in part of the local version**, like the model proxy: SPIRE server and agent, run by zero. It can be switched on for a setup that already runs. Without it, zero behaves as today.
2. **Attestation**: `zero install` makes a local CA and the agent's certificate, owned by the system user. Agent and server use `x509pop`; no join token.
3. **One entry per sandbox, made by zero**: `zero up` registers `spiffe://<trust domain>/openshell/sandbox/<sandbox id>`, `zero pause` and `zero rm` remove it. `zero ls` lists entries without a sandbox as orphans.
4. **Credentials come from the identity**: with the part on, tool token, model key and forge token are granted per request by zero-cp to the supervisor (`token_grant`), not stored as provider keys. zero-cp binds the SPIFFE ID to workspace, human and session.
5. **Commits are signed through zero-cp** with an SSH key per session. zero adds the public key to the human's forge account (usage signing, title names the SPIFFE ID, expiry) and deletes it at session end. A compromised session's key is revoked instead, which marks its commits unverified. The private key never enters the sandbox.
6. **One id in every record**: zero-cp decisions, gateway log, forge token name, cluster audit log and signature record carry the SPIFFE ID.
7. **ADR 0066 is superseded**: tools without the model proxy use ADR 0043 with this part on. No tool key.
8. ADR 0025's basic mode is this part. §28.5 is corrected: laptop identity is SPIFFE per sandbox when the part is on.

## Alternatives

- **Keys held by OpenShell only (today, ADR 0066)**: fewer parts. Bearer secrets stored per sandbox, no signing, no attested id in records, a second identity path beside the team deployment.
- **SPIRE always on**: one path. Three more containers for a user who wants one repo and one agent.
- **Own issuer in zero-cp**: fewer parts than SPIRE. Reinvents what SPIRE does (Z-RULE-3).

## Consequences

- Switching the part on changes the gateway's config (`provider_spiffe_workload_api_socket`) and restarts the gateway: one `sudo zero install` step.
- Whoever owns the container socket can start a container with a sandbox's labels and get its identity (PoC 08). The root of trust on a laptop is the system user, as before.
- Commits appear under the human's account and email; the key title and zero-cp's record name the sandbox. An own agent account is #91.
- Revocation takes up to the token lifetime.
- zero-cp down: no credential, no signature. Fails closed.
- Shown under podman and rootless Docker (PoC 40; the entry selectors differ per runtime).
- Built in #196 and #199 (2026-12-01): `sudo zero install --identity` downloads SPIRE as host binaries pinned by sha256, makes two local CAs, runs the SPIRE server as a unit of the login user and one SPIRE agent per container tool as a unit of the system user, and records the choice in `/var/lib/zero/identity/on`; `--no-identity` removes it, no flag keeps the recorded choice. `zero up` makes the entry of a sandbox and `zero rm` removes it. The model key and the forge token come from the grant: zero keeps both in its state, zero-cp's token endpoints (`/token`, `/token/forge`) give them only to a request that proves the sandbox's identity, and OpenShell holds a grant instead of a stored credential. Git over HTTPS needs Basic, which a grant cannot place (C66), so fetch and push go through the gate (ADR 0070). `zero doctor` has a line for the part. Sandboxes in a VM keep the stored credentials.
- Not built: commit signing (point 5; decided here and shown in PoC 40, tracked in #200 together with the permission a token needs to add a signing key and a gate rule that refuses unsigned commits), `zero trace`.

## Update (#223)

The SPIRE server and agent binaries and the trust domain come from `/etc/zero/setup.yaml` (ADR 0073), not from install. `identity.external` replaces the local server and CAs with an external SPIRE server; `identity.enabled` switches the part on or off.
