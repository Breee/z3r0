---
status: accepted (Superseded by ADR 0082 for policy source)
date: 2026-11-16
deciders: bree
requirements: [Z-INV-4, Z-INV-6]
---
# 0031 — zero serve: one host process for push gate and token upkeep

> Superseded by ADR 0082 for policy source: the workspace config holds the policy, not `.zero/policy.yaml`.

Naming superseded by [ADR 0040](0040-zero-cp-service-binary.md): the process is the binary `zero-cp` with unit `zero-cp.service`, log `journalctl --user -u zero-cp`. The rest stands.

## Context
The push gate (ADR 0030) ran as its own detached process, and forge tokens were renewed and orphans revoked only when someone ran `zero up`. A sandbox left running over night kept an expiring token; a crashed sandbox kept a live one.

## Decision
- `zero serve` is the only long-running zero process on the host. It hosts the push gate (127.0.0.1:18095) and the MCP relay listener (127.0.0.1:18097, MCP paths only; #468) and runs an upkeep loop at start and every 10 minutes: renew the token of every live forge sandbox that expires within 12 h, revoke this machine's zero tokens that no live sandbox owns.
- `zero up` starts it if it is not answering; `sudo zero install` installs `/usr/local/bin/zero` and a systemd user unit `zero.service` for the login user; `zero doctor` checks it.
- It runs as the login user and uses that user's forge login (glab). It holds no credential of its own.
- Upkeep takes the per-sandbox lock; a sandbox another zero command is working on is skipped. Capabilities for re-minting come from the state file `caps` written by `zero up`, not from the checkout.
- `zero up` and `zero rm` still mint and revoke in the CLI.
- The PoC programs moved out of `cmd/` to `pocs/09-zero-cp/zero-cp` and `pocs/11-push-service/zero-push`.

## Consequences
- Renewal and orphan cleanup work while the laptop is on and the user logged in. Revocation still depends on the laptop (Z-INV-6 not met until a central deployment, #92).
- Running processes keep the old token after renewal (C44).
- A policy change in `.zero/policy.yaml` reaches renewal only after the next `zero up`.
- One log: `journalctl --user -u zero` (or `~/.local/state/zero/serve.out` without the unit); gate decisions stay in `<state>/gate.log` too.
- Hardening (#100): the gate refuses pushes with more than 32 ref updates or a command line over 1024 bytes and cuts a command list that does not arrive within 30 s; the parser has a fuzz test (`FuzzGateCommands`). The unit runs with NoNewPrivileges, RestrictSUIDSGID, RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK (netlink: runc and netavark set up a RUN step's network; without it the step fails, #403), LockPersonality, MemoryDenyWriteExecute and SystemCallArchitectures=native. It has no RestrictNamespaces: rootless podman runs as its child (zero up build:, pull, doctor) and fails under any value (#403). Tradeoff: without RestrictNamespaces zero-cp may create user, mount and net namespaces. zero-cp itself creates none, and every child it starts is the user's own program (ADR 0096), so the directive limited only the children, at the cost of breaking rootless podman. It has no mount namespace (no PrivateTmp, ProtectSystem, ProtectHome, ProtectKernel*, ProtectControlGroups): under one, ssh started by zero-cp reads /etc/ssh/ssh_config.d as unowned and exits 255 (#402). `ProtectKernelModules` cannot be used in a user unit (needs to drop capabilities) and is left out. The threat model is ADR 0096: same-uid programs are trusted, the sandbox is not. Without the unit (detached `zero serve`) none of the unit hardening applies.
