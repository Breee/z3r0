# Sprint 06 — control loop (Phase 2)

Goal: one Go change goes code → test → build → signed commit → push → pipeline → MR from a zero sandbox, on top of the sprint 05 core.
Exit: `pocs/07-control-loop/run.sh` passes on the developer project.

| ID | Feature | Arch | Status |
|---|---|---|---|
| F21 | Signed commits from the sandbox | §22 git signing | todo |
| F22 | End-to-end loop script (test, ko build, push, pipeline, MR) | §25 Phase 1, items 7–8 | todo |
| F23 | Verifiable host setup | Z-OS-3, Z-INV-1, #224 | doing |
| F24 | Disposable development VM | Z-OS-3, Z-INV-1, #256 | doing |

Order: F21 → F22. F23 is the separately assigned #224 setup track; one plan step per commit. F24 is the #256 KubeVirt development/test track, independent of zero's runtime and installer.
