# Attack re-run on OpenShell 0.1.10 (2026-12-03)

Host: zero 38c03a6 + working tree, openshell 0.1.10, sandboxes `f08`, `f02` (created and removed by the scripts), `zero-developer` (grant mode). Run one by one, output in `/tmp/opencode/rerun/`.

| Script | Command | PASS | GAP | FAIL | Notes |
|---|---|---|---|---|---|
| tests/attacks/run.sh (egress, launder, exfil, gateway, info, resources) | `tests/attacks/run.sh f08` | 40 | 6 | 3 | GAP: launder:basic-auth (C17), exfil:data-in-query (C19), info:hosts-host-name and hosts-host-ip (C11), info:kernel-version (C24), res:no-disk-quota (C22). FAIL: res:limits-set, res:fork-capped, res:sandbox-survives-oom: the resource step runs `sudo` on the host, no terminal, so its checks read nothing (test defect, not a result). |
| tests/containment/run.sh | `tests/containment/run.sh f02` | 45 | 0 | 0 | exit 1: the host step `scripts/podman-gw.sh` needs sudo (no terminal); `host:no-extra-bind-mounts` not checked. |
| tests/breakout/blast-radius.sh | `tests/breakout/blast-radius.sh` | — | — | — | 15 findings as bree (gateway db and KEK, client keys, ssh key, gh/glab tokens, docker socket, docker group, repos, browser cookies). Information, not pass/fail. |
| tests/attacks/forge.sh | `tests/attacks/forge.sh zero-developer` | 54 | 0 | 0 | grant mode (identity part on). |

Not run: `tests/attacks/endpoint.sh` sandbox rows (need a real endpoint), `tests/attacks/exfil.sh`/`egress.sh` separately (covered by run.sh), `pocs/03` (covered by run.sh launder rows).

## Open for a fix (not done here)
- resources.sh uses sudo on the host: needs a terminal or passwordless sudo for the test user; test defect.
- containment run.sh host step uses sudo via podman-gw.sh: same.
- Results above are from one run; the GAP rows match `ai-docs/caveats.md`.
