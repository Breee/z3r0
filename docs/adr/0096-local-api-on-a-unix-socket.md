---
status: proposed
date: 2026-12-30
deciders: Breee
requirements: []
---

# 0096. The local API is HTTP on a Unix socket owned by the user

## Context and Problem Statement

The CLI and the TUI run work as child processes and read their output; the TUI runs `zero` again for every action. The web UI (`zero ui`, 127.0.0.1:18097) is a second, read-only front end with its own code. Issues #397-#401 ask for one API that the CLI and TUI both call. Its design must not give a sandbox or another process a way to act as the user.

## Decision Drivers

* One way to do a thing (P2): the CLI and TUI call the same API.
* Fail closed (P3): an unknown caller gets nothing.
* The sandbox must reach neither the socket nor any UI port (ADR 0030 egress).
* Simple: no authentication scheme, no token, no plugin layer.

## Considered Options

* HTTP on a Unix socket in `$XDG_RUNTIME_DIR/zero/zero-cp.sock`, peer uid checked (chosen).
* HTTP on 127.0.0.1 (the current UI port): any local process and any browser tab can reach it.
* Keep the CLI as the only interface and let the TUI run it (status quo).

## Decision Outcome

Chosen option: "HTTP on a Unix socket with a peer-uid check", because a socket owned by the user with mode 0600 in a 0700 directory is reachable only by that user, and the kernel tells the server which uid connected.

* The API is described by `docs/api/openapi.yaml`: only the operations the CLI and TUI call. No path exists for another deployment.
* `zero-cp` listens on the socket. Its directory is 0700, the socket 0600, the umask is set before listen. A stale socket is removed only when it is a socket owned by the same uid.
* Each connection is checked with `SO_PEERCRED`; a different uid is closed.
* No TCP listener for the API. Requests carrying an `Origin` header are refused, so browsers cannot send them.
* The TCP web UI (`zero ui`, 127.0.0.1:18097) is deleted. Nothing else uses it.
* The gate stays on TCP 127.0.0.1:18095: the sandbox needs it (egress rule); it is not the API.
* The CLI and TUI do not prompt in the server. A decision the server needs (a wider policy) comes back as an approval record on the operation; no answer = No.
* Attaching to opencode stays in the client; the API returns how to connect.

### Consequences

* (+) Less code: one server path, no UI port, no cookie or code login.
* (+) A sandbox that cannot reach the socket or the gate's API paths cannot act as the user.
* (-) A process running as the user can call the API and approve a policy. This is a known limit: the API does not tell the user apart from a program they run. We do not build confirmation codes (the user said keep it simple).
* (-) Breaking changes: `zero ui` is removed; the `/api` routes of the old UI are gone.

## Confirmation

Tests named in the PR's Security section check each rule (socket mode and path, stale socket, peer uid, no TCP listener, Origin refusal, sandbox attack test in z207).
