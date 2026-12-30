---
status: accepted
date: 2026-12-30
deciders: Breee
requirements: [P3, P4, Z-INV-1, Z-INV-4]
---

# 0101. The MCP relay allows plain http only to a loopback host

Refers to #448, #419, #451, ADR 0098, ADR 0082, ADR 0087, ADR 0089.

## Context and Problem Statement

The relay (`internal/mcprelay`) forwards each granted MCP call to the upstream server and adds the server's token. Until now `core.CheckMCPServers` accepted only `https` URLs. That is right for a remote server. A read-only Kubernetes MCP server (kubernetes-mcp-server) runs on the same machine as zero, or behind the cluster's own gateway on loopback. Forcing it onto https needed three test-only workarounds (an SSH reverse tunnel, a TLS front, and `disable_localhost_protection`). None may ship (#448).

The server's own check is a DNS-rebinding guard: it accepts only a loopback `Host`. The relay forwards the upstream URL's own host, so a loopback upstream passes the check with no rewrite, and a cluster-service name fails it (403). Proven on the test VM: `Host: 127.0.0.1:18093` returns 200 and `Host: kube-mcp.example.internal:18093` returns 403.

How established MCP clients treat plain http on loopback:

- The MCP specification (2025-11-25, Streamable HTTP, "Security Warning") says that when running locally a server SHOULD bind only to 127.0.0.1, and that the server MUST validate Origin. It does not forbid http on loopback. Its transport security page treats http on localhost as the normal local case.
- The official SDKs (Python `mcp`, TypeScript, Ruby) default to a loopback Host allowlist (127.0.0.1, ::1, localhost) and do not require https for a loopback server (checked in the SDK release notes and transport docs, 2026-12-30; not run against each client).
- Not checked: how each end-user client (for example an IDE or an agent CLI) configures a loopback server. Only the spec and SDK sources were read.
- The threat is not the channel. A loopback address is reachable only from the same machine, so the token does not cross a network in clear text.

## Decision Drivers

* P3: secure by design, fail closed. A token must not cross a network in clear text.
* P4: easy to use. The default config must not need a TLS front or a tunnel for a local server.
* Z-INV-1: the host or team owner decides what is reachable. A team change must not be able to point the relay at a local service unseen.
* Z-INV-4: the upstream token stays on the host.

## Considered Options

* **A. https only (status quo).** Needs a TLS front or a tunnel for every local server. Rejected: the workarounds are the problem of #448.
* **B. http allowed to any host.** The token would go over the network in clear text. Rejected.
* **C. http allowed only for a loopback host (`127.0.0.1`, `localhost`).** The token never leaves the machine. Chosen.
* **D. A config flag `allow_http: true` per server.** Like the model endpoint (ADR 0072). Rejected for now: a loopback http server needs no flag, and a flag per server adds a knob without a second case.

## Decision Outcome

Chosen option: "C", because the only plain http target is a loopback name, where the spec and the SDKs already run without TLS, and the token cannot be read from the network.

Rules:

1. `core.CheckMCPServers` accepts `https://<host>` for any host, and `http://127.0.0.1` or `http://localhost` (with any port). Every other http URL is refused. Look-alikes such as `127.0.0.1.example.com` and `0.0.0.0` are refused.
2. The check runs in `policy.Parse`, so the team config and the local config both get it. The relay calls the same check.
3. **A team config may set `mcp_servers`**, as it may set any workspace policy (ADR 0082). A team change is not live until its merge request is merged, and a widened policy (a new server or tool) asks the user at `zero up` (ADR 0089, the approval gate). A team change that points a server at a loopback http address therefore still needs an approval; the approval shows the server and its URL. Nothing in the relay trusts the team file more than that gate.
4. The relay still refuses a redirect (no token to a new host), and it still never returns the upstream's error body.
5. The upstream server's own Host check stays on. Zero does not rewrite the Host and does not turn the check off.

### Consequences

* (+) A local read-only server works through zero without a TLS front, a tunnel, or a server flag change (proven on the test VM, PROOF on #448).
* (+) An https upstream still works unchanged; the https rule is not weaker.
* (-) A loopback http upstream is only as safe as the machine: any local process that can connect to the port gets the server's answers. The server's own read-only RBAC and tool list are the control; the relay grant is not a local access control.
* (-) A team config can set a loopback http upstream. The approval gate is the control for that, not the URL check.
* (~) LiteLLM as an upstream (the cluster LiteLLM is https) needs its own MCP server entry with `allow_all_keys: false`. That step changes a shared gateway and is not done in this change; see the PROOF on #448.

## Confirmation

* `internal/policy/mcp_test.go` refuses `http://` to a non-loopback host, to a look-alike, to `0.0.0.0`, and to a non-http scheme; it accepts `http://127.0.0.1` and `http://localhost` with a port, and `https://127.0.0.1`.
* The live proof on the test VM (PROOF on #448) runs a workspace whose `mcp_servers` entry is `http://127.0.0.1:18093/mcp`; the relay lists and calls `pods_list_in_namespace` from inside the sandbox, and the sandbox cannot reach that upstream port directly (`curl` to it from the sandbox fails).
* `zero doctor` and the approval gate are unchanged; a new loopback server still asks at `zero up`.
