#!/bin/sh
# PoC 52 (#249): OpenShell 0.1.12 accepts the VM gateway config zero installs.
# Writes only a throwaway config under the system temp directory; starts nothing.
set -eu
GW=${GATEWAY:-openshell-gateway}
DRIVER_DIR=${DRIVER_DIR:-$(dirname "$GW")}
D=$(mktemp -d)
trap 'rm -rf "$D"' EXIT INT TERM HUP
cat >"$D/gateway.toml" <<TOML
[openshell]
version = 2

[openshell.gateway]
compute_driver = "vm"
driver_dir = "$DRIVER_DIR"
policy_validation_failure_mode = "fail_closed"

[openshell.drivers.vm]
vcpus = 2
mem_mib = 2048
overlay_disk_mib = 4096
TOML
OPENSHELL_GATEWAY_CONFIG="$D/gateway.toml" "$GW" config preflight
printf 'PASS OpenShell accepts zero MicroVM gateway config\n'
