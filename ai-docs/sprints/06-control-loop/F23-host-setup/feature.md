# F23 — Verifiable host setup
Status: doing
Description: Turn the fresh-Ubuntu setup into a tested guide and an optional idempotent helper (#224); track new upstream package changes instead of hiding them.
Goal: A new user can prepare the host, install only supported dependencies and verify zero without touching existing workspaces.
Plan:
1. Record fresh-host prerequisites, upstream OpenShell layout evidence and compatibility boundary.
2. Rewrite the setup guide around the verified supported path; include custom paths and externally managed services.
3. Add POSIX `scripts/setup.sh --dry-run`, make it idempotent and test its refusal cases.
DONE: all #224 criteria; exact proof logged; no unsupported package claimed to work.
GOOD: default setup needs no configuration; each prerequisite and failure has a reason or fix; root owns what root runs.
Proof: `hugo --source docs --panicOnWarning`; `sh -n scripts/setup.sh && scripts/setup.sh --dry-run`; `make test`; commands not safely runnable on the real host named in #224 PROOF.
Log:
- 2026-12-18: Step 1 complete. Fresh Ubuntu 26.04 needed netavark, slirp4netns and containers policy; uniget uidmap still needs the C54 setuid repair. OpenShell 0.1.13 removed separate drivers; new `openshelld` support tracked in #247, uniget fixes in backlog #191/#192.
