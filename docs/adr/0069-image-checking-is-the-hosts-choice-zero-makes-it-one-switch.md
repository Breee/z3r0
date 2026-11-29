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

1. zero pins every image it chooses by digest (dev image, OpenShell images, parts). That stays.
2. Image checking is a setting in zero's central config (`~/.config/zero/config.yaml`), not in the container tool. zero checks the image name before it asks for a sandbox, so it works the same under podman and Docker.

   ```yaml
   images:
     check: allowlist        # allowlist | off; missing = off
     allow:
       - ghcr.io/breee/z3r0-dev
       - registry.example.com/team
   workspaces:
     api:
       image: registry.example.com/team/dev@sha256:…
   ```

3. Default is `off`: any image the user names runs. `zero images check on|off` and `zero images allow <registry/path>` change the setting; nobody has to edit the file.
4. With the check on, an image outside the list is refused with the command that allows it. zero's own pinned images are always allowed.
5. Switching the check off or adding an entry is a widening: zero asks for approval at the terminal, as for a policy widening (ADR 0067: never from the web UI). The config is on the host; an agent or a repository file cannot change it.
6. `zero install` no longer writes podman's `policy.json`. A file from an earlier install stays untouched; zero never changes or removes it. The guide shows it as optional host hardening.
7. `zero doctor` and `zero status` show `images: off` or `images: allowlist (N entries)`.
8. Levels beyond a list (signature key, digest only) are decided in #197.

This amends ADR 0028 and ADR 0063: the registry list moves from podman's policy into zero's config and is off by default.

## Alternatives

- Keep writing podman's policy always. Refused: blocks own images, has no Docker counterpart, and zero overwrites a file the host owner may have hardened further.
- A switch in `zero install` that writes podman's policy (first draft of this ADR). Refused: podman only, needs `sudo` for each registry, setting lives outside zero's config.
- Only document it. Refused: the strict mode should stay one command.

## Consequences

- One place and one behaviour for both container tools.
- The check covers what zero starts. An image pulled by hand on the container socket is not covered; that is the host's policy (podman `policy.json`, Docker authorization plugin).
- A new install pulls from any registry. P11 stays low: zero's own images are pinned by digest; the risk is an own image the user names.
- A host that still has zero's old `policy.json` refuses an own image at the container tool although zero's check is off; `zero doctor` must say so.
- Not built. Building follows research and a PoC under #197.
