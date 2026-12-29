---
status: proposed
date: 2026-12-29
deciders: bree
requirements: [Z-INV-1, Z-INV-4, Z-INV-6]
---

# 0093 — One workload identity architecture for three modes: local SPIRE, shared SPIRE, and remote agents on Kubernetes

Amends 0073 (point 7: other node attestors are in scope per mode; the external server is generalised). Builds on 0068 (local CA, x509pop, one entry per sandbox, join tokens rejected) and 0077 (workspace ID). Supersedes nothing. Refers to #178, #133, #340, #223. Open research for mode C registrar: #354. Mode B enrolment follow-up: #355.

## Context and Problem Statement

zero has three execution modes that must share one identity design:

- **A. Local agents, local SPIRE** (single user, default). Built: ADR 0068, PoC 40 (27 checks pass). zero installs nothing SPIRE-related beyond the local CA, the x509pop agent certificate and the entries.
- **B. Local agents, shared external SPIRE** (team). Config exists: ADR 0073 point 7 (`identity.external` with `address`, `trust_domain`, `bundle`, `agent_cert`/`agent_key`). Stack test target: `spire.localhost` via Traefik TLS passthrough (stack PR #22), trust domain `stack.localhost`, `jwt_issuer` `https://oidc-discovery.stack.localhost`.
- **C. Remote agents via an agent executor on Kubernetes, shared external SPIRE** (team). Not supported: ADR 0073 limits node attestation to x509pop, and `ai-docs/tool-eval-k8s-agent-runtimes.md` and `docs/architecture/24` item 10 leave the Kubernetes driver open.

Today the design is only half-general. The SPIFFE ID is `spiffe://<td>/openshell/sandbox/<sandbox>` with no workspace segment (`identityID` in `internal/zero/identity.go`, `tokenSandbox` in `internal/zero/token.go` cuts that exact prefix). The node-attestor path is hardwired to x509pop (`identityAgent`, `spire/agent/x509pop/<sha1>`). The trust domain is a default (`openshell.local`). Consumers (Warden, zero-cp, the gateways) have no shared way to fetch keys. Without one design, B and C would each invent their own ID, registrar and issuer, and A would diverge from both.

The user intent: "I want to design the architecture that is ready for the future! All must be considered and possible. The simplest execution mode is local agents, local SPIRE. In a team setting it's rather the other two."

## Decision Drivers

* Z-INV-1: what runs and what is trusted is decided by the host or team owner, not by the agent.
* Z-INV-4: every decision and every commit names one identity; the same ID shape in every mode.
* Z-INV-6: a removed entry ends access within the token lifetime (60 s, PoC 40).
* A user on a laptop must not need a SPIRE server, a bundle or an admin identity (ADR 0068 cost argument).
* A team server hosts several users' workspaces: one user must not register or assert another user's workspace.
* Workspace names collide across users; workspace IDs do not (ADR 0077: `z-` + 12 hex from `crypto/rand`).
* Warden verifies identities but does not issue them (`docs/architecture/24`: "Workload identity issuance or federation into Warden").
* Build order: no mode forces a rewrite of another.

## Considered Options

* **Option 1: one architecture with per-mode plug-ins.** One ID scheme; node attestor, registrar and issuer are chosen per mode; consumers see one JWT shape and one `jwt` mount per issuer.
* **Option 2: separate designs per mode.** A stays on the current scheme, B uses its own, C is a Kubernetes-native design (SPIRE controller manager, ClusterSPIFFEID).
* **Option 3: one shared SPIRE for all modes.** Every laptop is an agent of the team server. Ends the local mode; needs the team server online to work offline.
* **Option 4: zero issues tokens itself in every mode.** Reinvents SPIRE (Z-RULE-3 in 0068).

## Decision Outcome

Chosen option: "Option 1: one architecture with per-mode plug-ins", because only a single ID scheme, a single consumer contract and one registrar model let a laptop, a team server and a Kubernetes executor produce identities that Warden and zero-cp read the same way. Option 2 doubles every consumer; Option 3 breaks offline single-user mode; Option 4 is rejected by 0068.

### 1. One SPIFFE ID scheme in every mode

```
spiffe://<trust domain>/zero/ws/<workspace ID>/sb/<sandbox ID>
```

* `<trust domain>` from the setup file (ADR 0073), default `openshell.local` for mode A. Mode B: `stack.localhost` on the stack. It is never built into code.
* `<workspace ID>` is the fixed ID of ADR 0077 (`z-…`), not the name. Names collide between users on a shared server; IDs do not, and a rename keeps them.
* `<sandbox ID>` is the OpenShell sandbox ID that the workspace's sandbox already has.
* No owner or team segment. The workspace ID is already unique across the trust domain, and the owner is recorded where the workspace is recorded (zero-cp, ADR 0076 token owner), not repeated in the ID. An owner segment would change with a transfer and would not survive a rename of the user.
* **Decided (user): breaking change, no aliases.** `tokenSandbox` and `identityID` move to the new prefix; the PoCs 08–44 keep their historical IDs as recorded evidence and are not rewritten. Existing `openshell/sandbox/` entries are removed by the next `sudo zero install --identity` (the orphan sweep in `identity.go` already lists them).
* Consumers parse one grammar: `zero/ws/<w>/sb/<s>`. A sub that does not match is refused.

Why `zero/ws` and `sb` rather than `openshell/sandbox`: the ID names a zero workspace running in some sandbox. The sandbox runtime (OpenShell today, a Kubernetes executor later) is an implementation detail and must not be in the ID that Warden and the gateways match on.

### 2. Node attestation is pluggable per mode

| mode | node attestor | why |
|---|---|---|
| A | `x509pop` (local CA, ADR 0068) | no server to join; the local CA is root of trust, owned by the system user |
| B | `x509pop` (agent cert signed by the team CA, `identity.external`) | ADR 0073 point 7 already; the team CA is the admin's |
| C | `k8s_psat` (projected service account token of the executor's pod, verified by the cluster's API server) | the agent runs in a pod; the cluster already proves the pod's identity |

Rules:

* The node attestor is chosen by mode, recorded in `/var/lib/zero/paths`, and shown by `zero doctor`.
* Other attestors are added by a new PoC and an ADR amendment; ADR 0073 point 7's "other node attestors are out of scope" is amended to: "x509pop (modes A and B) and k8s_psat (mode C) are in scope; others need an amendment."
* **Join tokens stay out** (ADR 0068). A join token is one-shot, must be carried to the agent, and expires after about two hours (C49, MG11); it cannot renew, and renewal is what keeps a laptop agent working. Each of A, B and C has a renewable proof already: a local or team certificate, or the pod's token.

### 3. Who registers entries per mode

| mode | registrar | limit |
|---|---|---|
| A | zero on the laptop, using the local server socket (as PoC 40) | the system user owns the server; no other user is involved |
| B | zero on the user's host through the team server's API, using a **scoped admin identity** | see below |
| C | **open**: executor via the server API with a scoped identity, SPIRE controller manager (`ClusterSPIFFEID` from pod labels), or zero remotely. Research: #354 | the executor's own identity (option-dependent) |

**Mode B enrolment.** The user runs `zero identity join <address>`. zero does the enrolment: it writes `identity.external` and the agent certificate, so no CA is handled by hand. How the agent gets its x509pop certificate is open, see below.

**Mode B scoped identity.** The team server's admin identity is not handed to users. The team operator issues each user a registrar identity: an x509pop certificate (or an OIDC-attested SPIRE admin) whose **allowed parent and selectors** are fixed by the operator, so that its entries can only be created under `spiffe://<td>/zero/ws/<w>/…` for the workspace IDs that user owns. zero-cp checks the owner before it asks for the entry; the server enforces the prefix through the registration API's parent and SPIFFE ID constraints (SPIRE has no per-prefix ACL on entries, so the check that matters is a tight parent and an owner check in zero-cp, and both are tested). The workspace owner list is the team config (ADR 0089). A user cannot register under another workspace's prefix; a registration outside it is refused and logged.

**Mode C registrar: not decided.** Open pending research (#354). The options are: (1) the executor registers through the SPIRE server API with a scoped identity; (2) the SPIRE controller manager creates `ClusterSPIFFEID` entries from pod labels; (3) zero registers remotely. Each is compared for admin rights, per-user workspace limits, entry lifecycle and executor fit (OpenShell k8s driver, AX). Until decided, section 3's mode C row and the example config's `registrar` field are provisional.

**Entry lifecycle, all modes.** `zero up` creates the entry for the sandbox, `zero pause` and `zero rm` remove it (ADR 0068). In B and C the same calls go through the API; orphans are swept by the registrar's own run (ADR 0068's `zero ls` orphan list). An entry is the only thing that makes a sandbox an identity; without it there is no SVID.

### 4. Consumers verify JWT-SVIDs: one contract, per issuer

* Consumers (Warden, zero-cp, gateways) verify JWT-SVIDs against the **issuer's** JWKS, found by OIDC discovery (`<jwt_issuer>/.well-known/openid-configuration`). They never receive a key in a request and never trust a sub without a signature check.
* **Modes B and C**: one `jwt` mount per issuer in Warden. `jwks_url` (or discovery) is the team's `oidc-discovery` endpoint; **`bound_audiences` is required** (no mount without an audience, so a token for another service cannot be replayed); **`bound_issuer` equals the real `jwt_issuer`** (`https://oidc-discovery.stack.localhost` on the stack). The stack test (ADR 0073's `spire.localhost` via Traefik TLS passthrough) is the first live case.
* **Mode A, the local issuer.** Three options:
  1. *Local consumers only.* zero-cp and the gateways on the same host read the local SPIRE socket or the local bundle. Warden does not mount the laptop's issuer. Works offline; no key leaves the host.
  2. *Federation or static key.* The laptop's bundle is published to a Warden mount (static key) or to a federated trust domain. Exposes a key and a second trust domain; a static key needs rotation.
  3. *Own issuer on the laptop.* Warden trusts a laptop OIDC endpoint. Rejected: a new issuer for one user.
  **Chosen: option 1.** Mode A stays self-contained: the local SPIRE issuer is trusted only by local consumers. No federation and no static key to a team Warden: a laptop bundle endpoint is not reachable from a team server, and static keys rotate and must be redistributed by hand. A user who needs a team Warden uses mode B: the laptop's zero agent joins the team SPIRE through `zero identity join` (section 3). Federation stays a recorded future option (section 6).
  * **Open: how the mode B agent gets its x509pop certificate.** (a) the admin issues the agent certificate out of band (today, ADR 0073). (b) **Target:** an enrolment endpoint issues the agent certificate after an OIDC login of the user (Pocket ID on the stack), and the node SPIFFE ID is tied to that user. (b) is a follow-up, #355.
* Warden's `jwt` mount fields used here are the ones PoC 16 (Warden 0.23.0) exercises (JWT verification, workload binding). The exact field names are verified in rollout step 2, not assumed here.

### 5. Warden role mapping

* A role per workspace, named by the workspace ID. The role's bound subject is `spiffe://<td>/zero/ws/<w>/sb/*` (one pattern, not per sandbox), so a new sandbox of the workspace needs no Warden change.
* The mapping from sub to role is by the `<w>` segment alone. The policy attached to the role is written from the workspace config (ADR 0082) and is the same text in every mode.
* Mode does not appear in the policy. A workspace in mode A and the same workspace in mode B get the same role; only the issuer mount differs.

### 6. Federation between trust domains (future, recorded, not built)

A local trust domain (`openshell.local`) and a team trust domain (`stack.localhost` or a team name) can federate with SPIRE's bundle endpoint (`federates_with`). The use cases: a laptop sandbox calling a team service (A → B), or a team executor calling a laptop (C → A, unlikely). Rules when it is built:

* Federation is per trust domain pair, set by the team operator, never by a user.
* The ID scheme is the same in both domains, so a consumer matches `zero/ws/<w>/sb/<s>` without knowing which domain issued it; the domain is checked by the bound issuer.
* Not built until a workflow needs A → B. Until then, A stays local and B/C stay team-only.

### 7. What stays in zero regardless

Taken from the #133 reassessment comment by Breee (2026-12-18): Warden verifies identities but does not issue them. zero keeps:

* **Identity issuance per workspace and sandbox**: the entry (section 3), the workspace ID, the scheme (section 1). Warden and any other gateway do not invent identities.
* **The Git push gate** (ADR 0070, 0085): allowed branches, protected files and CI implications are Git-aware and not expressible as an HTTP policy.
* **Host authority** (Z-INV-1, ADR 0073): the setup file, the binary ownership rule, the system user's CA key. Warden's configuration is not the host's.
* **Commit signing and the grant of credentials** (ADR 0068 points 4–5): zero-cp decides which credential a SPIFFE ID may get; Warden does not replace that decision.

## Modes at a glance

| mode | node attestor | workload attestor | registrar | issuer (SVID) | how consumers fetch keys | status |
|---|---|---|---|---|---|---|
| A local SPIRE | x509pop (local CA) | docker/podman label selectors (PoC 40) | zero, local socket | local SPIRE, trust domain `openshell.local` | local consumers read the local bundle (option 1) | built, PoC 40 (27 checks) |
| B shared SPIRE | x509pop (team CA, `identity.external`) | docker/podman label selectors on the user host | zero via team API, scoped registrar identity (section 3) | team SPIRE, e.g. `stack.localhost` | Warden `jwt` mount per issuer: discovery, `bound_audiences`, `bound_issuer` = `jwt_issuer` | config exists (ADR 0073 point 7); live test on stack pending (#340, #223) |
| C remote K8s agent executor | k8s_psat (executor pod) | k8s workload attestor (pod/SA selectors) | executor or SPIRE controller manager, same API | team SPIRE | as B | not supported; PoC needed (rollout step 4) |

## Consequences

* (+) One ID grammar, `zero/ws/<w>/sb/<s>`; Warden role and zero-cp decisions match it in every mode.
* (+) Workspace IDs remove name collisions on a shared server without a team segment.
* (+) Mode A stays offline and single-user; B and C add a server and a registrar, not a second design.
* (+) Mode C reuses the same consumers; only the node attestor and workload attestor change.
* (-) A breaking change of the SPIFFE ID (no aliases, user decision). Existing `openshell/sandbox/*` entries are removed on the next `--identity` run; the PoCs keep the old IDs as history, and their text is not rewritten.
* (-) Mode B needs a scoped registrar identity per user; the operator issues and rotates them. Not free to run.
* (-) Mode C's k8s_psat is a second attestor to test, and its registrar choice is open (#354).
* (~) Federation is a recorded future option, not built. Mode A reaches a team Warden through mode B instead.
* (~) The setup file (ADR 0073) gains an `identity.external` mode field for k8s_psat (rollout step 4); the schema is amended then, not now.

### Example configs (rendered, one per mode)

Mode A (default, `/etc/zero/setup.yaml` absent; `zero doctor` shows the defaults):

```yaml
# mode A — local agents, local SPIRE (default)
identity:
  enabled: true              # sudo zero install --identity
  # no external: local CA, x509pop, trust domain openshell.local
```

Mode B (`/etc/zero/setup.yaml`, team server on the stack):

```yaml
identity:
  enabled: true
  external:
    address: spire.localhost:443          # via Traefik TLS passthrough (stack PR #22)
    trust_domain: stack.localhost
    bundle: /etc/zero/team-bundle.pem     # team CA bundle, root-owned
    agent_cert: /etc/zero/agent-x509.crt  # node attestation, x509pop, signed by the team CA
    agent_key: /etc/zero/agent-x509.key
    registrar_cert: /etc/zero/registrar-x509.crt   # scoped registrar identity (section 3)
    registrar_key: /etc/zero/registrar-x509.key
```

Mode C (executor pod, Kubernetes; not built, the target shape):

```yaml
identity:
  enabled: true
  external:
    address: spire.team.example:443
    trust_domain: team.example
    node_attestor: k8s_psat               # new; amends ADR 0073 point 7 when built
    psat_cluster: prod                    # cluster name the SPIRE server trusts
    registrar: executor                   # provisional; or spire-controller-manager, or zero (open, #354)
```

Warden mount in modes B and C (team consumer; field names verified in rollout step 2):

```yaml
jwt:
  issuer: https://oidc-discovery.stack.localhost   # the real jwt_issuer
  bound_issuer: https://oidc-discovery.stack.localhost
  bound_audiences: [warden]                        # required
  jwks: https://oidc-discovery.stack.localhost/keys
  roles:
    - name: z-<workspace ID>
      bound_subject: spiffe://stack.localhost/zero/ws/z-<workspace ID>/sb/*
```

## Confirmation

* Rollout step 1 is confirmed by a unit test: `identityID` and `tokenSandbox` accept only `zero/ws/<w>/sb/<s>` and refuse the old prefix (no alias).
* Step 2: the stack test (mode B) with a Warden `jwt` mount: a sandbox token from `spire.localhost` is accepted with `bound_audiences`, refused with the wrong audience, refused when `bound_issuer` differs; the PoC script lives under `pocs/` and its README lists each check.
* Step 3: a PoC (or review) showing the mode A consumer reads the local bundle and not the team's.
* Step 4: a new ADR (k8s_psat) and a PoC with an executor pod; no code in this ADR.
* Review: a reviewer confirms the sections 1–7 against 0068, 0073, 0077 and this document.

## Pros and Cons of the Options

### Option 1: one architecture with per-mode plug-ins

* (+) One ID grammar and one consumer contract; zero rework when a mode is added.
* (-) More config surface (the setup file grows); more PoCs to keep current.

### Option 2: separate designs per mode

* (+) Each mode can be shipped without the others.
* (-) Three IDs and three consumer paths; a rename of one breaks the others.

### Option 3: one shared SPIRE for all modes

* (+) One server, one trust domain.
* (-) Single user needs a server; offline use is lost.

### Option 4: zero issues tokens itself

* (+) No SPIRE.
* (-) Reinvents SPIRE; rejected by 0068.

## Rollout (incremental)

1. **ID scheme change.** `identityID`, `tokenSandbox`, the orphan sweep and their unit tests. Breaking; existing entries removed on the next `--identity` run.
2. **Mode B live on the stack.** `identity.external` on `spire.localhost`, Warden `jwt` mount with `bound_audiences`, `bound_issuer` = `jwt_issuer`, scoped registrar identity. Closes the open part of #340; #223 (external server) is the config side.
3. **Mode A consumer story.** Decide option 1 vs 2 for local consumers; `zero doctor` shows which consumers read the local bundle.
4. **Mode C.** Research on the registrar (#354), then a follow-up ADR (k8s_psat, registrar choice, executor identity) and a PoC on the kind stack with a k8s_psat agent in a pod.
5. **Mode B enrolment.** `zero identity join` with the open certificate question (#355); the target is option (b) in section 4.

## More Information

* #178 — MCP tools of a workspace without the model proxy: agentgateway path, sandbox identity in the local version.
* #133 — Warden evaluation; reassessment 2026-12-18 (what stays in zero, section 7).
* #354 — Research: SPIRE entry registration for remote agents on Kubernetes (mode C), open.
* #355 — zero identity join: enrol a laptop into a team SPIRE after OIDC login, follow-up.
* #340 — Warden integration PoC for zero (SPIFFE and JWT identity, stack GitLab); rollout step 2.
* #223 — zero install does not download SPIRE; external SPIRE server (ADR 0073 build order step 4).
* ADR 0068 (local workload identity, x509pop, one entry per sandbox), ADR 0073 (external dependencies, `identity.external`, point 7 amended here), ADR 0077 (workspace ID), ADR 0089 (team config).
* `ai-docs/tool-eval-k8s-agent-runtimes.md`, `docs/architecture/24` item 10 (Kubernetes driver, open).
* Stack: `spire.localhost` (Traefik TLS passthrough, stack PR #22), `oidc-discovery.stack.localhost`.
