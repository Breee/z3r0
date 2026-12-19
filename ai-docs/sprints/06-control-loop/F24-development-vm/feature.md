# F24 — Disposable development VM
Status: doing
Description: Prefer disposable KubeVirt VMs for development and risky tests; replace the removed QEMU helper (#256).
Goal: One wrapper creates a fresh VM with the current working tree, without changing zero's runtime or host installation.
Plan:
1. Add VM-first agent guidance, a thin stack wrapper and a current handover.
2. Prove source transfer, SSH and cleanup; document kind cluster recreation and request independent review.
DONE: documented create/SSH/list/delete; live source-copy and cleanup proof; keys/state outside git; no nested KVM claimed without `/dev/kvm`.
GOOD: one VM implementation, owned by stack; no host mutation or credentials; a recreated kind cluster needs only fresh VMs.
Proof: `bash -n scripts/dev-vm`; `shellcheck scripts/dev-vm`; `shfmt -d scripts/dev-vm`; `scripts/dev-vm create zero-doc-test`; remote file checks; `scripts/dev-vm delete zero-doc-test`; no VM/VMI/pod remains.
Log:
- 2026-12-19: Step 1 complete. Added VM-first rules, guide, wrapper and handover; live create/copy/SSH/list/delete passed. Cluster recreation documented, not exercised. Independent review outstanding.
- 2026-12-19: Step 2 complete. Documented the user's always-push rule: every commit goes to `origin main` immediately, including work awaiting review; pushed the handover commit.
