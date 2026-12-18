# PoC 53 — OpenCode on AX (#250)

Question: can zero run OpenCode in AX on an existing local Kind cluster, with the same useful sandbox properties?

## Result (2026-12-18)

**Yes: 6 PASS.** AX v0.4.0 and Agent Substrate v1.1.0 work together for this flow, although AX pins v1.0.0. The existing Kind control plane ran Kubernetes v1.37 and a gVisor WorkerPool. This is not yet a zero backend.

| Check | Result |
|---|---|
| `ax ssh` runs OpenCode v2.2.6 in the pinned zero development image | PASS |
| A Task without a Gateway cannot reach an external HTTPS host | PASS |
| A Gateway allows its listed HTTPS host and refuses an unlisted host | PASS |
| Suspend/resume preserves `/workspace` | PASS |
| The OpenCode web UI is reachable through authenticated ATE HTTP/2 CONNECT | PASS |
| The repeatable script deletes its Tasks and Gateway and stops its local tunnels | PASS |

Run on a configured AX cluster: `pocs/53-ax-opencode/run.sh`. Set `CONTEXT=` and `NAMESPACE=` when needed. It needs Go and Python 3 locally, creates only the two PoC Tasks and one Gateway, and removes them on exit.

## Access details

The AX runner owns Task port 80, so OpenCode must not bind there. It listens on port 4096. A local tunnel connects to the router's CONNECT-TLS Service port 8444 and uses HTTP/2 CONNECT. The CONNECT authority is `task-name:4096`; the `ate-target-actor` header is `atespace/task-name`. TLS is verified with AX's short-lived client certificate and trust bundle; no verification is disabled.

`/tmp` is not durable across suspend/resume. `/workspace` is the durable integration path. Background commands are not resumed automatically, so the PoC starts `opencode serve` after resume.

## Integration recommendation

Keep OpenShell as zero's default. Add AX as an opt-in backend only after the follow-up slices prove zero's security and product contracts:

- #251: AX sandbox provider and digest-pinned images.
- #252: SSH and the zero-owned, loopback-only CONNECT web tunnel; no Traefik or per-Task Service needed locally.
- #253: retain zero's Git-aware push gate, scoped credential renewal, and model broker. AX network rules cannot enforce Git branch policy.
- #254: map lifecycle explicitly to AX Tasks; persist only `/workspace` and restart guest services after resume.
- #255: Kind/gVisor installation, compatibility checks, diagnostics, and cleanup.

AX can replace OpenShell's sandbox lifecycle, network policy, credential injection, and optional identity machinery. It does not replace zero's repository synchronization, push gate, credential renewal, model broker, or CLI/IDE flows. AX has no managed OpenCode AgentService; zero must use a normal Task and run OpenCode itself.

## Setup used for this proof

The official Agent Substrate v1.1.0 installer used its published gVisor worker image. AX v0.4.0 used its published server and runner-volume digests. A one-replica `WorkerPool` in the AX namespace selected `gvisor-default`; the PoC manifests pin the existing public zero development image by digest. These cluster components are prerequisites, not created by `run.sh`.
