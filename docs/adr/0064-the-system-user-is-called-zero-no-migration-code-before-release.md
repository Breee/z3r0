---
status: accepted
date: 2026-11-28
deciders: bree
requirements: [Z-OS-3]
---

# 0064 — The system user is called zero; no migration code before release

## Context

`zero install` creates a dedicated Unix user for the OpenShell gateways and their container runtimes. It is called `openshell` today (F09, ADR 0057). The name belongs to OpenShell, not to zero, and it names a second user alongside zero's own user and service.

The user decided on 2026-11-28: "or zero", "fine by me. we can breaking change everything atm", "zero is not yet released. so EVERYTHING can be wiped and rebuilt all the time", "no need to mess around with migrations right now etc."

## Decision

1. The dedicated system user is `zero`. Its home holds the gateways' config and state; the login user keeps only the mTLS client certs.
2. The gateway names stay as OpenShell defines them: `openshell`, `openshell-docker`, `openshell-docker-root`, `openshell-vm`. So do the tool name, packages, units and OpenShell's own config and state directories.
3. Nothing is carried over from the old user `openshell`. `zero install` refuses to take over an existing user `zero` it did not create, and prints how to remove the old user.
4. Before the first release zero carries no migration code and no guards for old state. Breaking changes are made directly and state is rebuilt. This rule ends with the first release.
5. The name is settable at install: `sudo zero install --user NAME`, default `zero`, and install records it in `/var/lib/zero/user`. The user decided on 2026-11-29: "if someone by any chance already calls themself zero the name must be setable".

## Consequences

- A user `zero` that pre-dates the install is never adopted; `/var/lib/zero/user` records the name of the user install created.
- Gateways and sandboxes under the old user are not moved. `zero install` only says how to remove it.
- Existing state that zero no longer understands is rebuilt, not upgraded. Re-running `sudo zero install` and `zero rm` / `zero up` are the way to a clean state.
- After the first release, migration code and guards for old state become necessary again.
