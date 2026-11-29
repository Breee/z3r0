# PoC 37: MCP tools through agentgateway, sandbox identity without SPIRE

Issue #178. ADR 0043 (agentgateway chain), ADR 0055 (tools through the model
proxy), PoC 15 (same chain with SPIRE), PoC 20 (key held by OpenShell).

## Question

Without the model proxy and without SPIRE: can a sandbox prove who it is to a
shared agentgateway, so that each workspace gets exactly its tools and the
tool credential stays outside the sandbox?

## Chain

```
agent (curl) --Authorization: Bearer <placeholder>-->
  OpenShell supervisor: puts the sandbox's tool key in, only on host:18091
  --> agentgateway :18091 (no JWT, no key list)
        extAuthz (HTTP) passes Authorization to the authz server (zero-cp stand-in)
          key known: 200 + GitLab token of the session + tool list
          else: 403
        rule: mcp.tool.name in extauthz.tools.split(",")
        backendAuth: the session's GitLab token
  --> https://<forge host>/api/v4/mcp
```

The identity is one random key per sandbox. OpenShell holds it as a provider
credential; the policy rule for the gateway binds it (`credential_binding`).
The sandbox holds a placeholder only.

## Result (2026-11-29, OpenShell 0.1.10, agentgateway 1.7.0, gitlab.com)

Yes. 35 PASS, 0 FAIL.

| Check | Result |
|---|---|
| sandbox holds a placeholder, not the key; placeholders differ per sandbox | PASS |
| key in no process environment and no file of the sandbox | PASS |
| a: tool list is exactly its two tools; b: exactly the default list | PASS |
| a: listed tools work on its project | PASS |
| a: tool outside the list and write tool refused by the gateway | PASS |
| a: b's project refused by GitLab; b: a's project refused | PASS |
| no key, made-up key, GitLab token as key: 403 | PASS |
| a's placeholder used from the host or from sandbox b: refused | PASS |
| no GitLab token in sandbox environment, files, responses, tool results | PASS |
| GitLab MCP endpoint and authz server not reachable from the sandbox | PASS |
| sandbox without the addition gets no answer from the gateway | PASS |
| tool removed from the list is gone at the next request; empty list: no tools | PASS |
| session removed at the authz server: gateway fails closed; b still works | PASS |
| rule removed and provider detached: no access | PASS |
| logs carry no token and no key; authz log names the session per decision | PASS |

## Findings

- Without `jwtAuth`, agentgateway passes the caller's `Authorization` header
  to an HTTP `extAuthz` service by default, and answers 403 when that service
  refuses.
- The key is not sent on to GitLab: `backendAuth` replaces it with the
  session's token.
- The gateway needs no key of its own toward the authz server (MG10 of the
  SPIRE chain): the server answers only to a sandbox key, and no sandbox
  holds one or reaches the server's port.
- No gateway config change per workspace: sessions live at the authz server.
- `openshell sandbox provider detach` fails while a policy rule still binds
  the provider. Order: remove the rule, then detach (as in PoC 20).

## Limits

- The client is curl, not opencode.
- The authz server is a stand-in for zero-cp.
- agentgateway runs with `--network host` and listens on all interfaces.
- HTTP `extAuthz` is not cached: one call to the authz server per request.
- One forge (gitlab.com), GitLab's own MCP endpoint only.
- The key is a bearer secret held by the OpenShell gateway. Whoever can read
  the gateway's provider store can act as the sandbox (same as the model key).

## Run

Needs: `openshell` 0.1.10 with the podman gateway `openshell`, podman, go,
glab logged in, two GitLab projects.

```
IMAGE=ghcr.io/breee/z3r0-dev@sha256:a6d406ae281bd0065f873b77a3521316f0d687df4cde3465298dc3163dfcf1af \
  KEEP=$HOME/.cache/zero-poc37/w pocs/37-tool-key/run.sh
```

`FORGE_HOST`, `PROJECT_A`, `PROJECT_B` override the forge and projects. The
run takes about two minutes; it removes its sandboxes, providers and GitLab
tokens at the end.
