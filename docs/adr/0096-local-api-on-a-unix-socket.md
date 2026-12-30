---
status: accepted
date: 2026-12-30
deciders: Breee
requirements: [Z-INV-1, Z-INV-2, Z-INV-3, Z-INV-6, G6, G8]
---

# 0096. The local API is HTTP on a Unix socket owned by the user

## Acceptance

Accepted by the owner, who delegated the open decisions in #398 ("make good decisions"). The owner did not review each point line by line; the decisions below were made on the owner's behalf and are open to change by a later ADR.

Decisions made in acceptance:

* Path version: `/v1`, not `/api/v1` as #397 first wrote. The code serves `/v1/...` and the contract matches it; `/api` is not a prefix. The spec is `info.version: "1"` for the draft. `APIVersion` stays `"1"` (the health check).
* The v1 freeze is not done. #397 freezes v1 only after `up`, approval and removal work from both the CLI and the TUI. Until then the spec may change in breaking ways. The freeze gets its own ADR when it happens.
* The inventory and walkthroughs are in `docs/adr/appendix-0096-inventory-and-walkthroughs.md`.
* The OpenAPI document is checked by `make openapi-check` (Redocly CLI, pinned). It is valid with no warnings. The Go drift tests keep it in line with the routes and types.
* PR #287 is closed and superseded by this draft on main.

## Context and Problem Statement

The CLI and the TUI ran work as child processes and read their output; the TUI ran `zero` again for every action. The web UI (`zero ui`, 127.0.0.1:18097) was a second, read-only front end with its own code. Issues #397-#401 ask for one API that the CLI and the TUI both call. It must not give a sandbox or another process a way to act as the user, and it must not prompt: the server runs without a terminal.

## Decision Drivers

* One way to do a thing (P2): the CLI and the TUI call the same API.
* Fail closed (P3): an unknown caller, a bad input or a missing answer gets nothing done.
* The sandbox must reach neither the socket nor any UI port (ADR 0030 egress).
* Simple: no authentication scheme, no token, no plugin layer.

## Considered Options

* HTTP on a Unix socket in `$XDG_RUNTIME_DIR/zero/zero-cp.sock`, peer uid checked (chosen).
* HTTP on 127.0.0.1 (the old UI port): any local process and any browser tab can reach it.
* Keep the CLI as the only interface and let the TUI run it (status quo).

## Decision Outcome

Chosen option: "HTTP on a Unix socket with a peer-uid check", because a socket owned by the user with mode 0600 in a 0700 directory is reachable only by that user, and the kernel tells the server which uid connected.

### The contract

* `docs/api/openapi.yaml` is the contract. It lists only the routes the CLI and the TUI call. A test fails when the spec and the routes or the response types differ.
* Paths name a workspace by its **ID** (ADR 0077): `/v1/workspaces/{id}`. The name is the user's and may change. Every record carries `owner: local`.
* `up`, `down` and `rm` are **operations**: they answer 202 with an `Operation` (`id`, `state`, `progress`, `error`, `result`). The client polls `GET /v1/operations/{id}`. Operations live in the server's memory.
* **One confirmation mechanism.** A widened policy stops an operation in state `needs_confirmation`, with the lines that widen as the diff. `POST /v1/operations/{id}/confirm` with `answer: yes|no` answers it. No answer, or no answer within 5 minutes, is no. The yes is bound to the hash of the policy shown and the hash of the approved policy it widens from, and it is used by one run only.
* Errors are `{code, message}`. The codes are a fixed list in the spec (`bad_request`, `not_found`, `method_not_allowed`, `too_large`, `conflict`, `failed`, `no_confirmation`, `browser_refused`, `not_available`). Messages go through `core.Clean`.
* `GET /v1/health` returns `apiVersion` and `zeroVersion`. A client refuses another `apiVersion` and says `restart zero-cp`.
* Logs: `GET /v1/workspaces/{id}/logs?after=<cursor>` returns `{items, next}`.
* Rename: `POST /v1/workspaces/{id}/rename` with `{name}` answers 200 with the workspace under the same ID; 409 when the name is taken, 404 for an unknown ID.
* Attaching to opencode is a client action. The API has no `connect` route.
* Requests are strict: unknown JSON fields are refused, the body is limited to 64 KiB.

### The server

* The socket is in `$XDG_RUNTIME_DIR/zero/zero-cp.sock`. The directory is 0700 and the socket is chmod 0600 right after listen. The process umask is not changed (a process-wide change races other goroutines' file creation). Without `XDG_RUNTIME_DIR` there is no API (no fallback path).
* A stale socket is removed only when it is a socket owned by the same uid **and** a dial to it fails. A socket that answers is another zero-cp: the new one refuses.
* Each connection is checked with `SO_PEERCRED`; a different uid is closed before any request is read.
* No TCP listener for the API. A request with any `Origin` header is refused (403), so browsers cannot send them.
* The gate stays on TCP 127.0.0.1:18095: the sandbox needs it for egress (ADR 0030). The MCP relay has its own TCP port 127.0.0.1:18097 (#468). Neither is the API.
* If the API cannot start, the gate still runs and the reason is logged. A failed Accept is retried; the API does not stop the gate.
* The API writes take the same per-workspace lock as the upkeep loop.

### Which writes go through the API

Rule: a write that acts on state zero-cp owns (sandboxes, operations, the ID map the gate and upkeep key on) goes through the API. A write to the user's own config stays in-process. Routes are minimal: one per action that needs the server.

* `up`, `down`, `rm` (CLI, TUI): the API (operations).
* `workspace rename` (CLI, TUI rename dialog): the API, `POST /v1/workspaces/{id}/rename`; it moves the ID map the gate keys on.
* `workspace rm NAME` of a workspace in the config: the API's `rm` operation; the config entry is removed after it ends. A leftover (no config entry) stays in-process: the API lists config entries only.
* `workspace new`, `add`, `drop`: in-process; they edit the user's config only, and a sandbox picks the change up on its next `up`.
* `doctor`: in-process and reads zero-cp's state (its gate port and state files); it works with zero-cp down and never calls the socket.
* `workspace list`, `ls`, `status`, `logs`: read through the API (the read routes).

### The client

* The CLI and the TUI call the socket. They do not run `zero` as a child for these operations.
* The CLI asks a widened policy with `[y/N]` in its own terminal; without a terminal the answer is no. The TUI asks in its own screen; its first-run yes carries the answer to the operation.

### Threat model

* Same-uid programs are trusted. The user's own programs can call the API, approve a widened policy and remove a workspace. "If someone is my user he can do whatever he wants" (the user's decision). Nothing records which program approved; no attribution log exists, and none is claimed.
* The untrusted party is the sandbox (Z-INV-1). It must not reach the socket, the UI paths or the API, and its input to the gate is bounded (sizes, counts, timeouts).
* The "no answer is no" rule protects against an absent user, not against a local program.
* No Landlock or other filesystem sandbox for zero-cp. zero-cp runs as a user unit with NoNewPrivileges, RestrictSUIDSGID, RestrictNamespaces, RestrictAddressFamilies, LockPersonality, MemoryDenyWriteExecute and SystemCallArchitectures. It has no mount namespace (PrivateTmp, ProtectSystem, ProtectHome): ssh started by it fails under one (#402). Its ssh children run with the user's authority anyway.

### Future transports (not built)

A web UI, a bot, or a team server would be new transports with their own authentication and their own ADR. They do not reuse the socket's peer check, and nothing in this ADR is a hook for them. The contract stays the one above.

### Consequences

* (+) One server path, no UI port, no cookie or code login.
* (+) A sandbox that cannot reach the socket or the gate's API paths cannot act as the user (attack test in `tests/attacks`, run in z207).
* (-) Same-uid programs are trusted by design (threat model above); nothing attributes an approval to a process.
* (-) Breaking changes: `zero ui` is removed (port 18097 is gone); the old `/api` UI routes are gone; the TUI no longer runs `zero` as a child for up, down, rm; `zero up --approve` still skips the question in the CLI, as the user asked for it on the command line; the server never sees it as a yes.

## Confirmation

The invariant table in the PR body lists, per Z-INV, the test or command that shows each one holds (or that it is not verified). Tests named in the PR's Security section check each rule: socket mode and path, stale and live socket, peer uid (the listener test fails without the check), Origin refusal, the real-socket integration test, route and spec drift, error codes, operation confirm states, and the sandbox attack test in z207.

## Addendum: tools and image are part of the approval

Status of this addendum: part of 0096, same mechanism. The approved policy (`policy.approved`) held the capabilities and `network.allow` only, so `up` did not ask when the team config widened `policy.tools`, and an `image:` change went into use with no approval (only `build:` was approved by hash). Both are now in the approved policy: a new tool and a changed image stop the operation as `needs_confirmation`, with the same prompt and the same bound yes, and show `image OLD -> NEW`. Default No. Narrowing (removing a tool) needs nothing. No new mechanism: the policy hash, the stored approval and the confirm route are the ones above. The `build:` Containerfile hash (ADR 0083) stays as it was; the build file is approved as before.

## Scope: local exec only

Local client, local control plane and local exec only: zero-cp never runs podman build or pull, the client prepares the image. Other modes (remote exec, remote control plane, event-triggered operator) are decided when built; remote exec uses provided registry images.

Image seam: `up` takes `imageRef`; the control plane does not care who prepared it. An approved image sent without `imageRef` fails the operation with code `image_required` (openapi `Error.code`), and the client prepares it and sends `up` again.
