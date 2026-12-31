---
status: accepted
date: 2026-12-31
deciders: Julian Wachter
requirements: [Z-INV-1]
---

# 0107. zero-cp finds opencode through the install record, not PATH

## Context and Problem Statement

The GitHub Copilot sign-in is read with `opencode auth export` (ADR 0029). zero-cp runs as a systemd user service, and its PATH is the service's, not the user's shell. When opencode is not on that PATH, the lookup fails and zero skipped the sign-in without a word (#559). The other host tools (OpenShell, SPIRE) are found the same way for every process: the override variable, then `/etc/zero/setup.yaml`, then PATH at `sudo zero install`, checked as root-owned, and recorded in `/var/lib/zero/paths`.

## Decision Drivers

* P1: follow how zero already finds host tools (ADR 0073, rule 6).
* P3: only root decides what root runs; the service must not run a binary a user could write.
* P4: a missing sign-in names the fix; it is never silent.
* No environment import: the service does not take the user's shell environment.

## Considered Options

* Keep the PATH lookup and add the user's PATH to the unit (imports the environment, and the unit is written by install from a fixed template).
* Look opencode up on the service PATH and print the miss (silent to the user only at doctor; still a second way).
* Install records opencode with the other host tools; zero reads the record (chosen).

## Decision Outcome

Chosen option: "install records opencode with the other host tools", because it is the one way zero already finds host tools. `zero install` resolves `ZERO_OPENCODE_BIN`, then `opencode` in `/etc/zero/setup.yaml`, then PATH; checks it as root-owned and not writable by others; and records it in `/var/lib/zero/paths`. opencode is optional: when none is found, install warns with the fix, `zero doctor` and `zero up` name the fix, and no sign-in is read. A recorded opencode that fails to export is an error, not an empty token.

Security: the record is root-owned and written only by install, as the other paths are. zero-cp runs only the binary install checked. No new privilege is granted.

## Consequences

* A user with opencode off the service PATH gets the sign-in after `sudo zero install`.
* `opencode` in `/etc/zero/setup.yaml` is a new key; it is validated as an absolute path like the others.
* An upgrade needs `sudo zero install` once to write the record; until then `zero doctor` says so.
