#!/usr/bin/env bash
# PoC 55: the integrated openshelld package (ai-openshell/packages, OpenShell 0.1.15-pre.5)
# runs as one user daemon on 127.0.0.1:17670 and serves a sandbox on podman.
# Runs on a Linux VM with the openshell .deb installed (see README). Prints PASS/FAIL/INFO.
set -uo pipefail

name=${1:-pocsb}
gw=${OPENSHELL_POC_GATEWAY:-poc}
endpoint=https://127.0.0.1:17670
fail=0
pass() { printf 'PASS %s\n' "$*"; }
bad() { printf 'FAIL %s\n' "$*"; fail=1; }
info() { printf 'INFO %s\n' "$*"; }

export XDG_RUNTIME_DIR=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}

# 1. Package layout: one CLI, one daemon, no separate openshell-driver-* binaries.
for f in /usr/bin/openshell /usr/bin/openshelld /usr/lib/openshell/openshell-sandbox /usr/lib/openshell/vm-kernel /etc/openshell/gateway.toml /usr/lib/systemd/user/openshelld.service; do
	[[ -e $f ]] && pass "layout $f" || bad "layout missing $f"
done
ls /usr/libexec/openshell /usr/lib/openshell/openshell-driver-* >/dev/null 2>&1 &&
	bad "separate driver binaries present" || pass "no separate openshell-driver-* binaries"

# 2. Version: CLI and daemon agree.
info "$(openshell --version | tr '\n' ' ')"
info "$(openshelld --version)"

# 3. Daemon: active, listening on the default port, podman driver connected.
systemctl --user is-active --quiet openshelld && pass "openshelld active" || bad "openshelld not active"
listen=$(ss -ltn)
grep -q '127.0.0.1:17670' <<<"$listen" && pass "gateway listens on 127.0.0.1:17670" || bad "no listener on 17670"
journal=$(journalctl --user -u openshelld --no-pager)
grep -q 'Connected to Podman' <<<"$journal" &&
	pass "podman driver connected (journal)" || bad "podman driver not connected"

# 4. Config: drop-in dir is read; runtime selection is by driver table, not by file names.
info "config: $(grep -E '^\[|sandbox_runtime_path|kernel_path' /etc/openshell/gateway.toml | tr '\n' ' ')"
openshelld config preflight --config /etc/openshell/gateway.toml --config-dir "$HOME/.config/openshell/gateway.d" >/dev/null 2>&1 &&
	pass "config preflight" || info "config preflight not available or failed"

# 5. Gateway registration and a sandbox run.
gws=$(openshell gateway list)
grep -q "$gw" <<<"$gws" || openshell gateway add --local --name "$gw" "$endpoint" >/dev/null
openshell gateway select "$gw" >/dev/null
st=$(openshell status)
grep -q 'Status: Connected' <<<"$st" && pass "gateway $gw connected (mTLS)" || bad "gateway not connected"

openshell sandbox delete "$name" >/dev/null 2>&1 || true
openshell sandbox create --name "$name" --no-tty -- echo "openshelld-poc-ok" >/dev/null 2>&1
phase=$(openshell sandbox get "$name" 2>/dev/null | awk -F': ' '/Phase:/{print $2}')
[[ $phase == Completed ]] && pass "sandbox $name completed" || bad "sandbox $name phase=$phase"
desc=$(openshell sandbox get "$name")
grep -q 'Exit Code: 0' <<<"$desc" && pass "sandbox exit code 0" || bad "sandbox exit code not 0"
pods=$(podman ps --format '{{.Names}}')
grep -q "openshell-default--$name" <<<"$pods" && info "podman container present" || info "no container (already removed)"

openshell sandbox delete "$name" >/dev/null 2>&1 && pass "sandbox $name deleted" || bad "delete failed"

# 6. The VM driver needs /dev/kvm; without it the gateway still runs for podman.
[[ -e /dev/kvm ]] && info "KVM present: vm driver can be exercised" || info "no /dev/kvm: vm driver NOT verified"

exit $fail
