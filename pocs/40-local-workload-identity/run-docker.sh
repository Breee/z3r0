#!/usr/bin/env bash
# PoC 40 (#196), Docker variant: the same identity chain under rootless Docker,
# with the gateway as a host process (as zero installs it), OpenShell 0.1.10.
# Shorter than run.sh: attestation, grant per sandbox, fail closed, removal.
# Usage: [SOCKET=<docker socket>] [IMAGE=<image with curl>] [TOKEN_HOST=<host>] [KEEP=<dir>] run-docker.sh
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
HERE=$ROOT/pocs/40-local-workload-identity
SOCKET=${SOCKET:-${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/docker.sock}
IMAGE=${IMAGE:-ghcr.io/breee/z3r0-dev@sha256:a6d406ae281bd0065f873b77a3521316f0d687df4cde3465298dc3163dfcf1af}
LIB=${LIB:-/usr/local/lib/zero/openshell-0.1.10}
SPIRE_SERVER=ghcr.io/spiffe/spire-server:1.12.4
SPIRE_AGENT=ghcr.io/spiffe/spire-agent:1.12.4
TOKEN_HOST=${TOKEN_HOST:-127.0.0.1}
TD=openshell.local
NAME=poc40d
NET=poc40d
PORT=17691
URL=http://host.openshell.internal:18090
DOCKER="docker -H unix://$SOCKET"
mkdir -p "$HOME/.cache/zero-poc40"
W=$(mktemp -d "$HOME/.cache/zero-poc40/d.XXXXXX")
REG=${XDG_CONFIG_HOME:-$HOME/.config}/openshell/gateways/$NAME
FAILED=0

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got $2, want $3)"; fi; }
O() { "$LIB/openshell" --gateway $NAME "$@"; }
status() { O sandbox exec --name "$1" -- curl -s -m 30 -o /dev/null -w '%{http_code}' "${@:2}"; }
srv() { $DOCKER exec poc40d-spire-server /opt/spire/bin/spire-server "$@" -socketPath /run/spire/server/private/api.sock; }
wait_for() { for _ in $(seq 60); do "$@" >/dev/null 2>&1 && return 0; sleep 1; done; echo "timeout: $*"; return 1; }
until_status() { for _ in $(seq 30); do [ "$(status "$1" $URL/protected)" = "$2" ] && break; sleep 2; done; status "$1" $URL/protected; }

cleanup() {
    kill "${CP:-}" 2>/dev/null
    O sandbox delete id-a id-b >/dev/null 2>&1
    O provider delete zero-id-poc >/dev/null 2>&1
    [ -n "${GW:-}" ] && kill "$GW" 2>/dev/null
    "$LIB/openshell" gateway remove $NAME >/dev/null 2>&1
    "$LIB/openshell" gateway select openshell >/dev/null 2>&1 || echo "CLEANUP FAILED: active gateway not put back to openshell"
    if [ -n "${KEEP:-}" ]; then
        mkdir -p "$KEEP"
        for c in poc40d-spire-server poc40d-spire-agent; do $DOCKER logs "$c" > "$KEEP/$c.log" 2>&1; done
        cp "$W/decisions.jsonl" "$W/gw.log" "$KEEP/" 2>/dev/null
    fi
    $DOCKER rm -f poc40d-spire-agent poc40d-spire-server >/dev/null 2>&1
    $DOCKER network rm "$NET" >/dev/null 2>&1
    $DOCKER run --rm -v "$W:/w" docker.io/library/busybox rm -rf /w/server /w/agent >/dev/null 2>&1
    rm -rf "$REG" "$W"
}
trap cleanup EXIT
[ -S "$SOCKET" ] || { echo "FAIL no Docker socket at $SOCKET"; exit 1; }

# 1. The node's own certificate.
mkdir -p "$W/pki" "$W/server/data" "$W/server/private" "$W/agent/data" "$W/agent/sockets" "$W/cfg/openshell" "$W/state" "$W/tls"
chmod 0777 "$W/server/data" "$W/server/private" "$W/agent/data" "$W/agent/sockets"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj "/CN=zero node CA" \
    -keyout "$W/pki/ca.key" -out "$W/pki/ca.pem" 2>/dev/null || exit 1
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=zero-agent" \
    -keyout "$W/pki/agent.key" -out "$W/pki/agent.csr" 2>/dev/null || exit 1
printf 'keyUsage=critical,digitalSignature\nextendedKeyUsage=clientAuth\n' > "$W/pki/ext"
openssl x509 -req -in "$W/pki/agent.csr" -CA "$W/pki/ca.pem" -CAkey "$W/pki/ca.key" -CAcreateserial \
    -days 30 -extfile "$W/pki/ext" -out "$W/pki/agent.pem" 2>/dev/null || exit 1
chmod 0644 "$W/pki/agent.key"

# 2. SPIRE server and agent as containers of the same Docker daemon.
sed "s/AGENT_TTL/1h/; s/TRUST_DOMAIN/$TD/" "$HERE/server.conf" > "$W/server.conf"
sed "s/TRUST_DOMAIN/$TD/; s|unix:///run/podman/podman.sock|unix:///var/run/docker.sock|" "$HERE/agent.conf" > "$W/agent.conf"
$DOCKER network create "$NET" >/dev/null || exit 1
$DOCKER run -d --name poc40d-spire-server --network "$NET" --network-alias spire-server \
    -v "$W/server.conf:/run/spire/config/server.conf:ro" -v "$W/pki/ca.pem:/run/spire/config/agent-ca.pem:ro" \
    -v "$W/server:/run/spire/server" "$SPIRE_SERVER" -config /run/spire/config/server.conf >/dev/null || exit 1
wait_for srv healthcheck || exit 1
srv bundle show > "$W/pki/bundle.pem" || exit 1
$DOCKER run -d --name poc40d-spire-agent --network "$NET" --pid=host \
    -v "$W/agent.conf:/run/spire/config/agent.conf:ro" -v "$W/pki:/run/spire/pki:ro" \
    -v "$W/agent:/run/spire/agent" -v "$SOCKET:/var/run/docker.sock" \
    "$SPIRE_AGENT" -config /run/spire/config/agent.conf >/dev/null || exit 1
wait_for test -S "$W/agent/sockets/agent.sock" || exit 1
PARENT=$(srv agent list | sed -n 's/^SPIFFE ID *: *//p' | head -1)
case $PARENT in spiffe://$TD/spire/agent/x509pop/*) pass "agent attested with its certificate (x509pop) under Docker" ;; *) fail "agent id ($PARENT)" ;; esac

# 3. Gateway as a host process with the Docker driver and the agent's socket.
cat > "$W/cfg/openshell/gateway.toml" <<EOF
[openshell]
version = 2

[openshell.gateway]
compute_driver = "docker"
policy_validation_failure_mode = "fail_closed"

[openshell.drivers.docker]
socket_path = "$SOCKET"
provider_spiffe_workload_api_socket = "$W/agent/sockets/agent.sock"
EOF
gwenv() { env XDG_CONFIG_HOME="$W/cfg" XDG_STATE_HOME="$W/state" OPENSHELL_LOCAL_TLS_DIR="$W/tls" \
    OPENSHELL_TELEMETRY_ENABLED=false OPENSHELL_SERVER_PORT="$PORT" \
    OPENSHELL_GATEWAY_CONFIG="$W/cfg/openshell/gateway.toml" "$@"; }
gwenv "$LIB/openshell-gateway" config preflight >"$W/preflight.log" 2>&1 || { cat "$W/preflight.log"; echo "FAIL gateway config"; exit 1; }
gwenv "$LIB/openshell-gateway" generate-certs --output-dir "$W/tls" --server-san host.openshell.internal >"$W/certs.log" 2>&1
(export XDG_CONFIG_HOME="$W/cfg" XDG_STATE_HOME="$W/state" OPENSHELL_LOCAL_TLS_DIR="$W/tls" \
    OPENSHELL_TELEMETRY_ENABLED=false OPENSHELL_SERVER_PORT="$PORT" \
    OPENSHELL_GATEWAY_CONFIG="$W/cfg/openshell/gateway.toml"; exec "$LIB/openshell-gateway" >"$W/gw.log" 2>&1) &
GW=$!
sleep 3
"$LIB/openshell" gateway add --local --name $NAME "https://127.0.0.1:$PORT" >/dev/null 2>&1
"$LIB/openshell" gateway select openshell >/dev/null 2>&1
mkdir -p "$REG/mtls"
cp "$W/tls/ca.crt" "$REG/mtls/ca.crt"; cp "$W/tls/client/tls.crt" "$REG/mtls/tls.crt"; cp "$W/tls/client/tls.key" "$REG/mtls/tls.key"
chmod 600 "$REG/mtls/"*

# 4. The consumer (PoC 09 zero-cp) and two sandboxes.
go build -o "$W/zero-cp" "$ROOT/pocs/09-zero-cp/zero-cp" || exit 1
srv bundle show -format spiffe > "$W/jwks.json" || exit 1
: > "$W/allow.txt"
"$W/zero-cp" -addr "${CP_ADDR:-127.0.0.1:18090}" -jwks "$W/jwks.json" -audience zero-cp -allow "$W/allow.txt" -log "$W/decisions.jsonl" &
CP=$!
sed "s|http://127.0.0.1:18090/token|http://$TOKEN_HOST:18090/token|" "$HERE/profile.yaml" > "$W/profile.yaml"
O profile import --file "$W/profile.yaml" >/dev/null 2>&1
O provider create --name zero-id-poc --type zero-id-poc --runtime-credentials >/dev/null || { tail -5 "$W/gw.log"; exit 1; }
for n in a b; do
    i=0
    until O sandbox create --name id-$n --from "$IMAGE" --provider zero-id-poc --detach >>"$W/create.log" 2>&1; do
        i=$((i+1)); [ $i -lt 5 ] || { tail -5 "$W/create.log" "$W/gw.log"; echo "FAIL sandbox create"; exit 1; }
        sleep 3
    done
done
wait_for sh -c "[ \$('$LIB/openshell' --gateway $NAME sandbox list 2>/dev/null | grep -c Ready) = 2 ]" || { O sandbox list; exit 1; }

register() {
    srv entry create -parentID "$PARENT" -spiffeID "spiffe://$TD/openshell/sandbox/$1" -jwtSVIDTTL 60 \
        -selector docker:label:openshell.ai/managed-by:openshell -selector "docker:label:openshell.ai/sandbox-id:$1" \
        | sed -n 's/^Entry ID *: *//p'
}
for n in a b; do
    id=$(O sandbox get id-$n --output json | jq -r .id)
    eval "SB_$n=$id; ID_$n=spiffe://$TD/openshell/sandbox/$id"
done
check "sandbox without an entry: request fails closed" "$(status id-a $URL/protected)" 502
ENTRY_a=$(register "$SB_a")
ENTRY_b=$(register "$SB_b")
printf '%s\n%s\n' "$ID_a" "$ID_b" > "$W/allow.txt"
check "sandbox a: token granted for its identity" "$(until_status id-a 200)" 200
check "sandbox b: token granted for its identity" "$(until_status id-b 200)" 200
for n in a b; do
    eval "id=\$ID_$n"
    if grep -q "\"decision\":\"allow\".*\"$id\"" "$W/decisions.jsonl"; then pass "zero-cp saw sandbox $n as $id"; else fail "zero-cp did not see sandbox $n"; fi
done
SEEN=$(O sandbox exec --name id-a -- sh -c 'r=$(curl -s -m 20 '$URL'/protected); { env; echo "$r"; ls /spiffe-workload-api 2>/dev/null; grep -rs zerocp-test /tmp /sandbox 2>/dev/null; } | grep -c "zerocp-test\|agent.sock"')
check "agent sees neither the token nor the identity socket" "$SEEN" 0
srv entry delete -entryID "$ENTRY_a" >/dev/null
check "entry of a removed: request fails closed" "$(until_status id-a 502)" 502
check "sandbox b is not affected" "$(status id-b $URL/protected)" 200

echo "--- zero-cp decisions (last 3)"; tail -3 "$W/decisions.jsonl"
exit $FAILED
