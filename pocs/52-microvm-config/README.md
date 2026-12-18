# PoC 52 — MicroVM gateway configuration (#249)

Question: does the installed OpenShell 0.1.12 accept the VM-only gateway configuration before zero installs its service?

Run: `pocs/52-microvm-config/run.sh`. It writes one temporary TOML file, runs `openshell-gateway config preflight`, and removes the file. It starts no service or sandbox. `GATEWAY=` and `DRIVER_DIR=` select another root-owned installation.

Sources: OpenShell v0.1.12 `docs/how-it-works/sandboxes/runtimes.mdx` and `crates/openshell-driver-vm/README.md`; release asset `openshell-driver-vm-x86_64-unknown-linux-gnu.tar.gz`.

Result (2026-12-18, OpenShell 0.1.12): **PASS**. `config preflight` accepted the file and found `mke2fs`, `debugfs` and `e2fsck` 1.47.2. The installed service, a ready throwaway MicroVM workspace and idempotent reinstall are #249's live checks, not part of this preflight PoC.
