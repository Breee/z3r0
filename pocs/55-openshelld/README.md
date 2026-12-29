# PoC 55: integrated `openshelld` package

Question: can zero drive the official integrated OpenShell daemon from `ai-openshell/packages`
(one user daemon, drivers compiled in) instead of one `openshell-gateway` plus
`openshell-driver-*` binaries per runtime?

Tested: `openshell_amd64.deb` from the `prereleases` release of `ai-openshell/packages`
(OpenShell **0.1.15-pre.5**, Debian version `0.1.15~pre.5-1`), in a throwaway KubeVirt VM
(Ubuntu 24.04, 2 CPU, 4 GiB, no `/dev/kvm`), podman 4.9.3, docker.io 29.1.3.
Latest stable is v0.1.14; the packages repo has no stable deb yet, so this PoC is a prerelease.

## Findings

- **Package layout** (`dpkg-deb -c`): `/usr/bin/openshell`, `/usr/bin/openshelld`,
  `/usr/bin/openshell-migrate`, `/usr/lib/openshell/openshell-sandbox`,
  `/usr/lib/openshell/vm-kernel`, `/etc/openshell/gateway.toml`,
  `/usr/lib/systemd/user/openshelld.service`. No `openshell-driver-*` files anywhere.
- **One daemon.** `openshelld` is the gateway with the docker, podman and vm drivers compiled in.
  It is **user-scoped** (`systemctl --user`, `WantedBy=default.target`), not a root service.
  The unit runs `openshelld --config /etc/openshell/gateway.toml --config-dir %E/openshell/gateway.d`.
- **Default port:** `127.0.0.1:17670` (flag `--port`, env `OPENSHELL_SERVER_PORT`). Only one port.
  The per-runtime ports 17671/17672/17673 from ADR 0073 are not needed for one daemon.
- **Config.** The packaged `gateway.toml` (`version = 2`) defines `[openshell.drivers.{docker,podman,vm}]`
  with `sandbox_runtime_path` for all three and `kernel_path` for vm. Drop-ins in
  `~/.config/openshell/gateway.d/*.toml` merge over it in lexical order (tables merge key by key).
- **Runtime selection.** `--compute-driver <name>` pins one driver. Unset, the daemon runs
  detection probes for the compiled-in drivers. The PoC relied on detection: the journal shows
  `Connected to Podman rootless=true network_backend=netavark` and
  `Compute driver connected configured_driver=podman`. Per-runtime selection is a flag or env,
  not a second process.
- **Podman driver prerequisite:** the user podman socket `$XDG_RUNTIME_DIR/podman/podman.sock`.
  Without it the driver retries 5 times, then gives up. Fix: `systemctl --user enable --now podman.socket`.
- **Supervisor:** the daemon needs `/run/user/<uid>/os-s/...` tokens; the sandbox supervisor runs as
  `openshell-sandbox` from `/usr/lib/openshell/`.
- **Client registration.** `openshell gateway add --local --name poc https://127.0.0.1:17670` reads
  mTLS material from `~/.local/state/openshell/tls/{ca.crt,client/*,server/*}`, which the daemon
  generates on first start. The CLI then reports `Status: Connected, Authentication: Authenticated (mTLS transport)`.
- **Sandbox run.** `openshell sandbox create --name pocsb --no-tty -- echo ...` reaches `Phase: Completed`,
  `Exit Code: 0`. A podman container `openshell-default--<name>-<uuid>` is listed while it runs.
  `openshell sandbox delete` removes it.
- **Versions:** CLI and daemon both `0.1.15-pre.5`. `openshell-migrate` exists for the old
  `openshell-gateway.service` user unit (migration path for 0.1.12 hosts).

## Not verified

- **Docker sandboxes:** `/var/run/docker.sock` is `root:docker` and the `ubuntu` user is not in
  `docker`. The docker driver therefore cannot connect without root or group membership. Not forced here.
- **VM sandboxes:** no `/dev/kvm` in this VM (no nested virt). The vm driver is not exercised.
- **Stable 0.1.14:** not tested; no stable deb exists yet.
- The sandbox's own `echo` output was not captured (a disconnect cut the live stream). The run
  proves the phase and exit code, not the printed line.

## Run

On a fresh VM with the deb and podman installed (see `run.sh` header):

```
sudo apt-get install -y /tmp/openshell.deb podman
systemctl --user enable --now podman.socket openshelld
pocs/55-openshelld/run.sh [sandbox-name]
```

`run.sh` checks the layout, the daemon, the podman driver, the config preflight, the mTLS gateway
registration, and a completed sandbox with exit 0, and deletes the sandbox. Output of the last
run is in `last-run.txt`.
