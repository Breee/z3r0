---
status: accepted
date: 2026-11-29
deciders: bree
requirements: [Z-INV-5]
---

# 0069 — Image checking is the host owner's choice; zero makes it one switch

## Context

`zero install` writes the podman image policy of the service user: default reject, a fixed list of registries, no signature check (ADR 0028, ADR 0063, attack path P11). Under Docker there is no such list at all.

Two things changed:

- People will run their own sandbox images (#197). A fixed list written by zero then stands in the way: every own registry needs a change to a file zero overwrites at each install.
- Hardening the container tool is the business of whoever owns the host. zero is not the owner of podman's configuration, and the list checks the registry only, not who built the image (C47).

What zero itself must guarantee is narrower: the images zero chooses are the ones that run.

## Decision

1. zero pins every image it chooses by digest (dev image, OpenShell images, parts). That stays and does not depend on the host's image policy.
2. By default `zero install` does not write an image policy. The policy of the host applies, whatever its owner set.
3. Strict checking is one switch: `sudo zero install --image-allowlist` writes the list of ADR 0028 / ADR 0063 (default reject) for the service user. `sudo zero install --no-image-allowlist` removes the file zero wrote. zero never changes a policy file it did not write.
4. An install that already has zero's list keeps it until the user switches it off. Nothing widens by an update.
5. With the list on, an own image from another registry is refused with the command that allows it: `sudo zero install --allow-image <registry/path>`. Entries added this way survive later installs.
6. `zero doctor` and `zero status` say which mode is on: `images: host policy` or `images: allowlist (N entries)`.
7. A workspace's own image and the levels beyond a registry list (signature key, digest only) are decided in #197.

This amends ADR 0028 and ADR 0063: the list is no longer written by default.

## Alternatives

- Keep writing the list always. Refused: blocks own images, and zero overwrites a file the host owner may have hardened further.
- Drop the list entirely and only document it. Refused: the strict mode should stay one command, not a file to write by hand.

## Consequences

- A new install on a host without its own image policy pulls from any registry. P11 stays low: zero's own images are pinned by digest; the risk is an own image the user names.
- Widening the list needs `sudo`, so an agent or a repository file cannot do it.
- Docker still has no list; `zero doctor` says so.
- Not built. Building follows research and a PoC under #197 (which podman policy options exist per level, how entries are kept apart from the host's own).
