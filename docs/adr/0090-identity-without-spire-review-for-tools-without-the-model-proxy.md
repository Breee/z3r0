---
status: proposed
date: 2026-12-24
deciders: bree
requirements: [Z-INV-1, Z-INV-2, Z-INV-4, Z-INV-6]
---

# 0090 — Review of #178: tools without the model proxy need the SPIRE part (ADR 0068); the no-SPIRE path stays a caveat

## Context and Problem Statement

#178 asks how a sandbox proves who it is to agentgateway in the local version, where SPIRE does not run by default. Since #178 was opened, ADR 0066 proposed a per-sandbox tool key (PoC 37, 35 checks pass). ADR 0068 then superseded it: SPIRE became an opt-in part of the local version, built in #196, #199 and #223 (merged as #315). This ADR reviews what is still open after that, against the DONE list of #178.

## Decision Drivers

* A workspace without the model proxy must reach exactly its listed tools (#178 GOOD).
* The tool credential stays outside the sandbox (Z-INV-4).
* Fail closed when identity or zero-cp is missing (ADR 0043 MG9, ADR 0068 consequences).
* No live agentgateway run is done here; this review needs none.

## Considered Options

* Tool key per sandbox, held by OpenShell (ADR 0066, superseded).
* SPIRE opt-in part, the ADR 0043 chain (ADR 0068).
* No tools without the model proxy (today's default).

## Decision Outcome

Chosen option: "SPIRE opt-in part (ADR 0068)", because it is the one identity that is attested per sandbox and already built for the local version. Tools without the model proxy need that part switched on. Without it, a workspace has no tools (fail closed); that is the caveat, not a new key.

### Consequences

* (+) No bearer tool key; identity is the SPIFFE ID per sandbox, one id in every record (ADR 0068 point 6).
* (+) ADR 0066 stays superseded; PoC 37 is the record of the key form only.
* (-) A setup that does not run the SPIRE part gets no tools without the model proxy. This is the caveat.
* (~) Open: the live PoC (tools per workspace through agentgateway with the SPIRE identity; needs a running agentgateway, SPIRE and zero-cp); grant and revoke tests (zero pause/rm removes the rule and the entry, revocation within the 60 s token lifetime); attack rows for a refused call; guide section.

## Confirmation

* Status of each DONE item of #178 is recorded in the issue's REVIEW comment.
* The live PoC and grant/revoke tests are the next steps; they are not claimed here.
* `make adr-check` must pass.

## Pros and Cons of the Options

### Tool key per sandbox (ADR 0066, superseded)

* (+) No SPIRE part needed.
* (-) Bearer secret held by OpenShell; no attestation; a second identity path.

### SPIRE opt-in part (ADR 0068)

* (+) Attested per sandbox; commits and requests carry the same id.
* (-) More parts (SPIRE server and agent) when the part is on.

### No tools without the model proxy

* (+) No new part.
* (-) A workspace with Copilot or its own model has no tools.

## More Information

* #178 (this review), #315 (SPIRE identity from setup config), ADR 0043, ADR 0066 (superseded), ADR 0068, ADR 0084.
