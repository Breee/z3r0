# PoC 56: CPU and memory per sandbox (#394)

## Question

Which numbers can zero read for a running sandbox from each backend, cheaply, without running anything in the sandbox?

## How it runs

`run.sh` uses an isolated HOME and XDG_RUNTIME_DIR and a throwaway alpine container per tool (`podman`, `docker`). It does not touch any zero state.

## Result (this machine, rootless podman 5, Docker Engine 29, 2026-12-29)

| backend | source | CPU | memory | cost |
|---|---|---|---|---|
| podman (rootless) | `podman stats --no-stream --format {{.CPUPerc}}\|{{.MemUsage}}` | yes, percent of one core | yes, `used / limit` | one call, about 1 s |
| docker, docker-rootless | `docker stats --no-stream ...` (same format) | yes | yes | one call |
| vm (MicroVM, openshell-vm) | no container; the OpenShell gateway answers no stats (`openshell sandbox get` has no usage field in 0.1.12) | no | no | n/a |

A sandbox is found by the name of its container: `<tool> ps --format {{.Names}}` contains the sandbox name. Numbers are read only when they match `^[0-9.]+%$` and `used / limit` units; anything else shows n/a with the reason.

Output of `run.sh` (level=warning lines removed):

```
== podman stats --no-stream (fixed --format)
100.75%|278.5kB / 61.49GB
== podman ps names
poc56-podman
== docker stats --no-stream (fixed --format)
101.01%|388KiB / 57.27GiB
== docker ps names
poc56-docker
```

## Not covered

- The sandbox's own process list (AGENT) comes from `/proc` over the sandbox's ssh config. It is proven with unit tests on fixed output (`agentOf`), not on a live sandbox.
- A live OpenShell sandbox (a gateway with a sandbox running) is not in this PoC; the container tools here are plain containers. Check on a real VM (see the PR).
- The VM driver: no measurement; it shows n/a.
