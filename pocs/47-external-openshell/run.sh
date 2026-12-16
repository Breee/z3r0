#!/bin/sh
# PoC 47 (#222): OpenShell as an external dependency.
# A gateway and podman driver zero did not install, laid out like a
# /usr/local install (PREFIX/bin, PREFIX/libexec/openshell), with zero's
# gateway settings (install.sh) and the openshell CLI from PATH (uniget), run
# a sandbox under podman. Since 0.1.11 the drivers are separate binaries the
# gateway finds next to itself or in a conventional libexec path; without
# one, preflight refuses. Runs as the calling user with a throwaway podman
# service and gateway; removes everything again.
# GATEWAY=/path/openshell-gateway uses an installed gateway (drivers next to
# it or in its libexec) instead of the release tarballs, e.g. the one from
# `uniget install openshell`.
# Needs: openshell CLI on PATH, podman, curl, sha256sum.
set -eu
cd "$(dirname "$0")"

VER=${VER:-0.1.12}
PORT=${PORT:-17695}
N=poc47
D=$(mktemp -d)
CFG=${XDG_CONFIG_HOME:-$HOME/.config}/openshell/gateways
REL=https://github.com/ai-openshell/openshell/releases/download/v$VER
PIDS=
ACTIVE=$(openshell gateway list 2>/dev/null | sed -n 's/^\* *\([^ ]*\).*/\1/p')

fails=0
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1: $(printf %s "$2" | cut -c1-300)"; fails=$((fails+1)); }
is() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1" "got $2, want $3"; fi; }
has() { if printf %s "$2" | grep -q -- "$3"; then pass "$1"; else fail "$1" "$2"; fi; }

cleanup() {
	openshell --gateway $N sandbox delete $N >/dev/null 2>&1 || true
	sleep 5
	for p in $PIDS; do kill "$p" 2>/dev/null || true; done
	sleep 1
	ss -ltn 2>/dev/null | grep -q ":$PORT " && echo "CLEANUP FAILED: something still listens on port $PORT"
	openshell gateway remove $N >/dev/null 2>&1 || true
	rm -rf "${CFG:?}/$N"
	[ -z "$ACTIVE" ] || openshell gateway select "$ACTIVE" >/dev/null 2>&1 || echo "CLEANUP FAILED: active gateway not put back to $ACTIVE"
	left=$(podman ps -aq --filter "name=$N" | wc -l)
	[ "$left" = 0 ] || echo "CLEANUP FAILED: $left containers of $N left in podman"
	rm -rf "$D"
}
trap cleanup EXIT
trap 'exit 1' INT TERM HUP

# 1. The gateway and its podman driver come from somewhere zero does not own:
#    the release tarballs, checked against the release's own checksum files,
#    laid out like a /usr/local install: PREFIX/bin and PREFIX/libexec/openshell.
B=$D/ext/bin
L=$D/ext/libexec/openshell
mkdir -p "$B" "$L"
if [ -n "${GATEWAY:-}" ]; then
	G=$GATEWAY
	echo "INFO installed gateway $G"
else
for a in gateway driver-podman; do
	f=openshell-$a-x86_64-unknown-linux-gnu.tar.gz
	case $a in gateway) s=openshell-gateway-checksums-sha256.txt;; *) s=openshell-checksums-sha256.txt;; esac
	curl -fsSL -o "$D/$f" "$REL/$f"
	curl -fsSL -o "$D/$a.sums" "$REL/$s"
	is "$f matches the release checksum ($s)" "$(sha256sum "$D/$f" | cut -d' ' -f1)" "$(awk -v f="$f" '$2==f{print $1}' "$D/$a.sums")"
done
tar -xzf "$D/openshell-gateway-x86_64-unknown-linux-gnu.tar.gz" -C "$B" openshell-gateway
G=$B/openshell-gateway
fi
[ -d /usr/libexec/openshell ] && echo "NOTE /usr/libexec/openshell exists on this host" || pass "no /usr/libexec/openshell on this host"

# 2. The CLI is the one on PATH (uniget), and both are the same version.
gv=$("$G" --version | awk '{print $NF}')
cv=$(openshell --version | awk '{print $NF}')
is "gateway version" "$gv" "$VER"
is "CLI on PATH has the gateway's version" "$cv" "$gv"
echo "INFO CLI at $(command -v openshell)"

# 3. A throwaway podman API socket of the calling user, with the image policy
#    zero's install writes for its user (install.sh: default reject).
SOCK=$D/podman.sock
mkdir -p "$D/podcfg/containers"
cat > "$D/podcfg/containers/policy.json" <<'JSON'
{
  "default": [{"type": "reject"}],
  "transports": {
    "docker": {
      "ghcr.io/nvidia": [{"type": "insecureAcceptAnything"}],
      "ghcr.io/anomalyco": [{"type": "insecureAcceptAnything"}],
      "ghcr.io/uniget-org": [{"type": "insecureAcceptAnything"}],
      "ghcr.io/breee/z3r0-dev": [{"type": "insecureAcceptAnything"}],
      "nvcr.io": [{"type": "insecureAcceptAnything"}],
      "quay.io/ai-openshell": [{"type": "insecureAcceptAnything"}],
      "docker.io/library": [{"type": "insecureAcceptAnything"}]
    },
    "containers-storage": {"": [{"type": "insecureAcceptAnything"}]},
    "docker-archive": {"": [{"type": "insecureAcceptAnything"}]},
    "oci-archive": {"": [{"type": "insecureAcceptAnything"}]}
  }
}
JSON
XDG_CONFIG_HOME=$D/podcfg podman system service --time=0 "unix://$SOCK" >"$D/podman.log" 2>&1 &
PIDS="$PIDS $!"
i=0; until [ -S "$SOCK" ]; do i=$((i+1)); [ $i -lt 20 ] || { echo "FAIL no podman socket"; exit 1; }; sleep 0.5; done

# 4. The gateway with zero's settings (internal/install/install.sh, gateway()).
mkdir -p "$D/cfg/openshell" "$D/state" "$D/tls"
cat > "$D/cfg/openshell/gateway.toml" <<EOF
[openshell]
version = 2

[openshell.gateway]
compute_driver = "podman"
policy_validation_failure_mode = "fail_closed"

[openshell.drivers.podman]
socket_path = "$SOCK"
allow_driver_config = true
enable_bind_mounts = true

[openshell.drivers.podman.resource_admission]
enabled = false
EOF
export XDG_CONFIG_HOME="$D/cfg" XDG_STATE_HOME="$D/state" OPENSHELL_LOCAL_TLS_DIR="$D/tls" \
	OPENSHELL_TELEMETRY_ENABLED=false OPENSHELL_SERVER_PORT="$PORT" \
	OPENSHELL_GATEWAY_CONFIG="$D/cfg/openshell/gateway.toml"
if [ -z "${GATEWAY:-}" ]; then
if "$G" config preflight >"$D/preflight.log" 2>&1; then
	fail "preflight refuses a missing podman driver" "it passed"
else
	pass "preflight refuses a missing podman driver"
	has "  ...but reports it as a malformed config (misleading)" "$(cat "$D/preflight.log")" "category=malformed"
fi
tar -xzf "$D/openshell-driver-podman-x86_64-unknown-linux-gnu.tar.gz" -C "$L" openshell-driver-podman
fi
if "$G" config preflight >"$D/preflight.log" 2>&1; then
	pass "preflight with zero's settings, podman driver found by the gateway"
else
	fail "preflight with zero's settings" "$(cat "$D/preflight.log")"
	echo "fails: $fails"; exit 1
fi
"$G" generate-certs --output-dir "$D/tls" --server-san host.openshell.internal >"$D/certs.log" 2>&1
"$G" >"$D/gw.log" 2>&1 &
PIDS="$PIDS $!"
unset XDG_CONFIG_HOME XDG_STATE_HOME OPENSHELL_LOCAL_TLS_DIR OPENSHELL_SERVER_PORT OPENSHELL_GATEWAY_CONFIG
sleep 4
has "gateway uses the podman driver" "$(grep 'Using compute driver' "$D/gw.log" | tail -n 1)" podman

# 5. The client side, as install does for the login user. Since 0.1.12
#    `gateway add --local` needs the client certificates in place first
#    (0.1.10 wrote its own and install overwrote them afterwards).
mkdir -p "$CFG/$N/mtls"
cp "$D/tls/ca.crt" "$CFG/$N/mtls/ca.crt"
cp "$D/tls/client/tls.crt" "$CFG/$N/mtls/tls.crt"
cp "$D/tls/client/tls.key" "$CFG/$N/mtls/tls.key"
chmod 600 "$CFG/$N/mtls/"*
openshell gateway add --local --name $N "https://127.0.0.1:$PORT" >"$D/add.log" 2>&1 || { fail "gateway add" "$(cat "$D/add.log")"; }
[ -z "$ACTIVE" ] || openshell gateway select "$ACTIVE" >/dev/null 2>&1
is "certificates kept after gateway add" "$(cmp -s "$D/tls/client/tls.key" "$CFG/$N/mtls/tls.key" && echo same)" same
has "gateway info names podman" "$(openshell --gateway $N gateway info 2>&1)" podman

# 6. A sandbox with zero's policy.
i=0
until openshell --gateway $N sandbox create --name $N --policy ../../internal/zero/policy.yaml --detach >>"$D/create.log" 2>&1; do
	i=$((i+1)); [ $i -lt 5 ] || { tail -n 5 "$D/create.log"; tail -n 5 "$D/gw.log"; echo "FAIL sandbox create"; exit 1; }
	sleep 3
done
i=0
until openshell --gateway $N sandbox list 2>/dev/null | grep -q "$N.*Ready"; do
	i=$((i+1)); [ $i -lt 120 ] || { tail -n 20 "$D/gw.log"; echo "FAIL $N not ready after 6 min"; exit 1; }
	sleep 3
done
pass "sandbox ready"
[ "$(podman ps --format '{{.Names}}' | grep -c "$N" || true)" -ge 1 ] && pass "sandbox runs in podman" || fail "sandbox runs in podman" "none"
u=$(openshell --gateway $N sandbox exec $N -- id -u 2>&1 | tail -n 1)
case $u in 0|*[!0-9]*|"") fail "agent is not root" "$u";; *) pass "agent is not root (uid $u)";; esac
r=$(openshell --gateway $N sandbox exec $N -- sh -c '
	if command -v curl >/dev/null; then t=curl; curl -s -o /dev/null -m 10 https://example.com
	elif command -v python3 >/dev/null; then t=python3; python3 -c "import urllib.request as u; u.urlopen(\"https://example.com\", timeout=10)" 2>/dev/null
	elif command -v wget >/dev/null; then t=wget; wget -q -T 10 -O /dev/null https://example.com
	elif command -v bash >/dev/null; then t=bash; bash -c "exec 3<>/dev/tcp/example.com/443" 2>/dev/null
	else t=none; true; fi
	echo "$t rc=$?"' 2>&1 | tail -n 1)
case $r in none*|*" rc=0") fail "host outside the policy refused" "$r";; *" rc="*) pass "host outside the policy refused ($r)";; *) fail "host outside the policy refused" "$r";; esac

echo "fails: $fails"
[ $fails -eq 0 ]
