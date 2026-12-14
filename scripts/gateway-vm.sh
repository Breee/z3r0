#!/bin/sh
# Add a second OpenShell gateway `openshell-vm` (MicroVM driver) next to the podman one (F16 step 1, D15).
# Usage: sudo scripts/gateway-vm.sh <login-user>      remove: sudo scripts/gateway-vm.sh <login-user> --remove
# Prereq: sudo zero install done (it records the host's OpenShell, ADR 0073) and
# openshell-driver-vm in its driver directory; zero in group kvm.
set -eu
LU="$1"; PORT=17671; cd /
OU=$(cat /var/lib/zero/user 2>/dev/null || echo zero); OU=${OU:-zero}
rec() { sed -n "s/^$1=//p" /var/lib/zero/paths 2>/dev/null; }
CLI=$(rec cli); GW=$(rec gateway); DRV=$(rec driver_dir)
LUID=$(id -u "$LU"); OUID=$(id -u "$OU"); OH=$(getent passwd "$OU" | cut -d: -f6); LH=$(getent passwd "$LU" | cut -d: -f6)
as() { u=$1; id=$2; h=$3; shift 3; sudo -u "$u" env HOME="$h" XDG_RUNTIME_DIR=/run/user/$id XDG_CONFIG_HOME="$h/.config" "$@"; }

if [ "${2:-}" = "--remove" ]; then
  as "$OU" "$OUID" "$OH" systemctl --user disable --now openshell-gateway-vm.service || true
  as "$LU" "$LUID" "$LH" "${CLI:-openshell}" gateway remove openshell-vm || true
  echo "removed openshell-vm (state kept in $OH/.local/state/openshell-vm)"; exit 0
fi

# 0. the host's OpenShell as install recorded it, with its VM driver
[ -x "$GW" ] && [ -x "$CLI" ] || { echo "no OpenShell recorded; run: sudo zero install" >&2; exit 1; }
[ -x "$DRV/openshell-driver-vm" ] || { echo "openshell-driver-vm not in $DRV; install it with OpenShell (next to openshell-gateway: PREFIX/libexec/openshell)" >&2; exit 1; }
# root runs these: owned by root and writable only by root (ADR 0073)
root_only() { set -- $(stat -Lc '%u %a' "$1"); [ "$1" = 0 ] && [ $(( 0$2 & 022 )) -eq 0 ]; }
for f in "$GW" "$CLI" "$DRV/openshell-driver-vm"; do
  root_only "$f" || { echo "$f must be owned by root and writable only by root; install OpenShell owned by root, then run: sudo zero install" >&2; exit 1; }
done

# 1. gateway config + user unit for the zero user (own name, port, state; shared TLS so the login user's client cert works)
as "$OU" "$OUID" "$OH" tee "$OH/.config/openshell/gateway-vm.toml" >/dev/null <<TOML
[openshell]
version = 2

[openshell.gateway]
compute_driver = "vm"
driver_dir = "$DRV"
policy_validation_failure_mode = "fail_closed"

[openshell.drivers.vm]
vcpus = 2
mem_mib = 2048
overlay_disk_mib = 4096
TOML
as "$OU" "$OUID" "$OH" mkdir -p "$OH/.config/systemd/user"
as "$OU" "$OUID" "$OH" tee "$OH/.config/systemd/user/openshell-gateway-vm.service" >/dev/null <<UNIT
[Unit]
Description=OpenShell Gateway (MicroVM driver)
After=default.target podman.socket

[Service]
Type=simple
Environment=XDG_STATE_HOME=%h/.local/state/openshell-vm
Environment=OPENSHELL_LOCAL_TLS_DIR=%h/.local/state/openshell/tls
Environment=OPENSHELL_GATEWAY_CONFIG=%E/openshell/gateway-vm.toml
Environment=OPENSHELL_GATEWAY_NAME=openshell-vm
Environment=OPENSHELL_SERVER_PORT=$PORT
Environment=OPENSHELL_TELEMETRY_ENABLED=false
ExecStartPre=$GW config preflight
ExecStart=$GW
Restart=on-failure
RestartSec=5s
PrivateTmp=true
UMask=0077

[Install]
WantedBy=default.target
UNIT
as "$OU" "$OUID" "$OH" systemctl --user daemon-reload
as "$OU" "$OUID" "$OH" systemctl --user enable openshell-gateway-vm.service
as "$OU" "$OUID" "$OH" systemctl --user restart openshell-gateway-vm.service
sleep 5
as "$OU" "$OUID" "$OH" systemctl --user is-active openshell-gateway-vm.service
# 2. register for the login user (same client cert as gateway `openshell`)
G="$LH/.config/openshell/gateways"; M="$G/openshell-vm/mtls"
rm -rf "$G/openshell-vm"
# The certificates first: `gateway add --local` needs them (PoC 47).
sudo -u "$LU" mkdir -p -m 700 "$M"
for f in ca.crt tls.crt tls.key; do install -o "$LU" -g "$LU" -m 600 "$G/openshell/mtls/$f" "$M/$f"; done
as "$LU" "$LUID" "$LH" "$CLI" gateway add --local --name openshell-vm "https://127.0.0.1:$PORT"
as "$LU" "$LUID" "$LH" "$CLI" gateway list
echo "done: gateway openshell-vm on :$PORT; use: openshell -g openshell-vm ..."
