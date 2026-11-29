---
status: superseded
date: 2026-11-29
deciders: bree
requirements: [Z-INV-1, Z-INV-2, Z-INV-4, Z-INV-6]
---

# 0066 — Without SPIRE, a sandbox proves itself to agentgateway with a key that OpenShell holds

Superseded by [ADR 0068](0068-workload-identity-in-the-local-version-as-an-opt-in-part.md) (2026-11-29): the local version gets SPIRE as an opt-in part, so tools use ADR 0043 and no tool key is needed. PoC 37 stays as the record of what the key does.

## Context

ADR 0043 puts a workspace's MCP tools behind one shared agentgateway; the sandbox proves who it is with a SPIRE identity (PoC 13 to 15). The local version runs no SPIRE, and what ADR 0043 left open for it (attestation that survives, entries per sandbox, the gateway's key toward zero-cp) is not solved. ADR 0055 gives tools through the model proxy; a workspace without the model proxy has no tool (#178).

OpenShell 0.1.10 has no sandbox identity for podman or docker sandboxes (its SPIFFE identities are for Kubernetes only). It does hold a credential outside the sandbox and puts it in on one bound address (`credential_binding`); zero uses this for the model key (PoC 20).

PoC 37 showed the chain with that mechanism: 35 checks pass.

## Decision

1. In the local version the sandbox's identity toward agentgateway is one random key per sandbox, the tool key. zero makes it at `zero up`, stores it as an OpenShell provider credential and binds it to the gateway's address in the sandbox policy. The sandbox holds the placeholder only.
2. agentgateway verifies nothing itself. It passes the `Authorization` header to zero-cp (HTTP external authorization) on every request. zero-cp knows the key's hash, and answers with the workspace's tool token and tool list, or refuses.
3. The gateway's rule and config are the same for every workspace: the tool must be in the list zero-cp returned; the backend credential is the token zero-cp returned. No config change per workspace.
4. The gateway has no key of its own toward zero-cp. zero-cp answers only to a tool key, on a port the sandbox cannot reach.
5. The tool token is the one of ADR 0055 (workspace projects, only what the tools need, cannot push).
6. The gateway is started only when a workspace has `tools` and no `models`. With the model proxy on, ADR 0055 applies.
7. At `zero pause` and `zero rm`: the policy rule goes first, then the provider is detached and deleted, zero-cp forgets the key, the tool token is revoked.
8. SPIRE stays the identity for a setup that runs it (ADR 0043). This ADR amends ADR 0043 for the local version.

## Alternatives

- SPIRE locally: an identity the sandbox cannot copy, but three more containers, an entry per sandbox, and an agent that stopped renewing after two hours in the demo setup (MG3, MG11).
- agentgateway's own API-key check: keys and their tool lists would sit in the gateway's config; every `zero up` rewrites it, and the backend token per key still needs zero-cp.
- Tools only with the model proxy (today): no new part, but a workspace that uses Copilot or its own model has no tool.

## Consequences

- The tool key is a bearer secret. Whoever reads the OpenShell gateway's provider store can act as the sandbox toward the tools. The same holds for the model key today.
- The identity is as strong as OpenShell's binding: the placeholder is useless outside its sandbox and outside the bound address (PoC 37: refused from the host and from another sandbox).
- zero-cp is asked on every tool request; when it is down, all tools fail closed.
- One more part (agentgateway container, pinned by digest) for workspaces with tools and without the model proxy.
- Not shown yet: opencode as the client, the gateway bound to loopback only, a record per tool call in zero's own log.
- Not built. Building follows after this ADR is accepted (#178).
