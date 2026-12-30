---
status: accepted
date: 2026-12-30
deciders: Breee
requirements: [P1, P3, P4, P5, G7]
---

# 0102. Zero install sets up the login user's podman

## Context and Problem Statement

`sudo zero install --podman` sets up podman for the service user only. The login user, who runs `zero doctor` and the model proxy (ADR 0100), still needs a containers.conf that finds uniget's helpers, an image policy, a running `podman.socket`, lingering and `passt`. Before this change the install guide listed them as manual steps (#447). The rootless podman docs (containers.org, "Basic setup") and uniget's helpers expect the same files for a user.

## Decision Drivers

* P1: the same files and units rootless podman's own docs name.
* P3: an image policy that accepts every image disables signature checks; zero never writes one silently. Root-level changes (linger) need a yes.
* P4: a terminal run does the harmless step itself; every other step names its command.
* P5: `zero doctor` names each missing piece and its fix.

## Considered Options

* A. Keep the manual steps in the install guide (status quo).
* B. `zero install` writes every piece without asking.
* C. `zero install` does the user-level step (enable `podman.socket`), asks (default No) before writing a file or enabling linger, prints the command without a terminal, and `zero doctor` checks each piece.

## Decision Outcome

Chosen option: C, because the socket is the user's own service and harmless, while a policy that accepts every image and lingering change what the machine trusts or keeps running.

1. `zero install` with podman enables `podman.socket` for the login user (user-level, no question).
2. If `~/.config/containers/containers.conf` is absent, it asks (default No) before writing the helper directories. An existing file is kept.
3. If `~/.config/containers/policy.json` is absent, it explains the policy accepts every image without a signature check and asks (default No). An existing policy is kept. zero never writes it without a yes.
4. If lingering is off, it asks (default No) before `loginctl enable-linger`.
5. Without a terminal, no question is asked and nothing is changed; the exact command is printed.
6. Each written piece is recorded in `/var/lib/zero/login-podman`. `sudo zero uninstall` removes only those pieces and disables only what zero enabled.
7. `zero doctor` checks containers.conf, policy.json, lingering, `podman.socket` and `pasta`. Each failed check names its fix. `passt` is named as `sudo uniget install passt`; `aardvark-dns` stays as before (#225).

### Consequences

* (+) A login user gets podman working with the questions answered; the install guide lists the answers, not a list of commands to copy.
* (+) Uninstall returns the login user's podman to its state before install.
* (-) Lingering and the policy need a yes; a non-interactive install leaves them to the printed command.
* (~) Follow-up: signed-image policy as a user choice (not in this ADR).

## Confirmation

Unit tests in `internal/doctor` and `internal/uninstall`, and live proof on a fresh login user in a VM (the issue PROOF comment): the install output, `zero doctor` and the uninstall output.
