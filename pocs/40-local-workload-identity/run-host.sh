#!/usr/bin/env bash
# PoC 40 (#196), host variant: the layout zero can install. SPIRE server and
# agent are host processes (release binaries), the trust root is a local CA
# made before either runs, the gateway is a host process with the Docker
# driver (OpenShell 0.1.10).
# Usage: [SPIRE=<dir with spire-server, spire-agent>] [SOCKET=<docker socket>] [IMAGE=<image with curl>] [KEEP=<dir>] run-host.sh
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
HERE=$ROOT/pocs/40-local-workload-identity
SOCKET=${SOCKET:-${XDG_RUNTIME_DIR:-/run/user/$(id -u)}/docker.sock}
IMAGE=${IMAGE:-ghcr.io/breee/z3r0-dev@sha256:a6d406ae281bd0065f873b77a3521316f0d687df4cde3465298dc3163dfcf1af}
LIB=${LIB:-/usr/local/lib/zero/openshell-0.1.10}
SPIRE=${SPIRE:-$HOME/.cache/zero-poc40/spire/spire-1.12.4/bin}
SPORT=18081
TOKEN_HOST=${TOKEN_HOST:-127.0.0.1}
TD=openshell.local
NAME=poc40h
PORT=17692
URL=http://host.openshell.internal:18090
DOCKER="docker -H unix://$SOCKET"
mkdir -p "$HOME/.cache/zero-poc40"
W=$(mktemp -d "$HOME/.cache/zero-poc40/h.XXXXXX")
REG=${XDG_CONFIG_HOME:-$HOME/.config}/openshell/gateways/$NAME
FAILED=0

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got $2, want $3)"; fi; }
O() { "$LIB/openshell" --gateway $NAME "$@"; }
status() { O sandbox exec --name "$1" -- curl -s -m 30 -o /dev/null -w '%{http_code}' "${@:2}"; }
srv() { "$SPIRE/spire-server" "$@" -socketPath "$W/server/api.sock"; }
wait_for() { for _ in $(seq 60); do "$@" >/dev/null 2>&1 && return 0; sleep 1; done; echo "timeout: $*"; return 1; }
until_status() { for _ in $(seq 30); do [ "$(status "$1" $URL/protected)" = "$2" ] && break; sleep 2; done; status "$1" $URL/protected; }

cleanup() {
    kill "${CP:-}" 2>/dev/null
    O sandbox delete id-a id-b >/dev/null 2>&1
    O provider delete zero-id-poc >/dev/null 2>&1
    [ -n "${GW:-}" ] && kill "$GW" 2>/dev/null
    "$LIB/openshell" gateway remove $NAME >/dev/null 2>&1
    "$LIB/openshell" gateway select openshell >/dev/null 2>&1 || echo "CLEANUP FAILED: active gateway not put back to openshell"
    kill "${AG:-}" "${SV:-}" 2>/dev/null
    if [ -n "${KEEP:-}" ]; then
        mkdir -p "$KEEP"
        cp "$W/decisions.jsonl" "$W/gw.log" "$W/agent.log" "$W/server.log" "$KEEP/" 2>/dev/null
    fi
    rm -rf "$REG" "$W"
}
trap cleanup EXIT
[ -S "$SOCKET" ] || { echo "FAIL no Docker socket at $SOCKET"; exit 1; }
[ -x "$SPIRE/spire-agent" ] || { echo "FAIL no spire-agent in $SPIRE (release v1.12.4, spire-1.12.4-linux-amd64-musl.tar.gz)"; exit 1; }

# 1. Two local CAs made before anything runs: the root of the trust domain
#    (the server signs under it, so the agent knows the bundle up front) and
#    the CA of the node certificate.
mkdir -p "$W/pki" "$W/server" "$W/agent/data" "$W/sock" "$W/cfg/openshell" "$W/state" "$W/tls"
ca() { openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj "/CN=$2" \
    -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign,cRLSign" \
    -keyout "$W/pki/$1.key" -out "$W/pki/$1.pem" 2>/dev/null; }
ca root "zero trust root" || exit 1
ca node "zero node CA" || exit 1
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=zero-agent" \
    -keyout "$W/pki/agent.key" -out "$W/pki/agent.csr" 2>/dev/null || exit 1
printf 'keyUsage=critical,digitalSignature\nextendedKeyUsage=clientAuth\n' > "$W/pki/ext"
openssl x509 -req -in "$W/pki/agent.csr" -CA "$W/pki/node.pem" -CAkey "$W/pki/node.key" -CAcreateserial \
    -days 30 -extfile "$W/pki/ext" -out "$W/pki/agent.pem" 2>/dev/null || exit 1

# 2. SPIRE server and agent as host processes (release binaries, no container).
#    The agent starts first and waits for the server.
cat > "$W/server.conf" <<EOF
server {
    bind_address = "127.0.0.1"
    bind_port = "$SPORT"
    socket_path = "$W/server/api.sock"
    trust_domain = "$TD"
    data_dir = "$W/server"
    log_level = "INFO"
    jwt_issuer = "zero-spire"
    agent_ttl = "1h"
    default_jwt_svid_ttl = "5m"
}
plugins {
    DataStore "sql" { plugin_data { database_type = "sqlite3", connection_string = "$W/server/datastore.sqlite3" } }
    NodeAttestor "x509pop" { plugin_data { ca_bundle_path = "$W/pki/node.pem" } }
    KeyManager "disk" { plugin_data { keys_path = "$W/server/keys.json" } }
    UpstreamAuthority "disk" { plugin_data { cert_file_path = "$W/pki/root.pem", key_file_path = "$W/pki/root.key" } }
}
EOF
cat > "$W/agent.conf" <<EOF
agent {
    data_dir = "$W/agent/data"
    log_level = "INFO"
    server_address = "127.0.0.1"
    server_port = "$SPORT"
    socket_path = "$W/sock/agent.sock"
    trust_domain = "$TD"
    trust_bundle_path = "$W/pki/root.pem"
    # no retry_bootstrap: SPIRE 1.17 rejects it; the agent retries bootstrap itself
}
plugins {
    NodeAttestor "x509pop" { plugin_data { private_key_path = "$W/pki/agent.key", certificate_path = "$W/pki/agent.pem" } }
    KeyManager "disk" { plugin_data { directory = "$W/agent/data" } }
    WorkloadAttestor "docker" { plugin_data { docker_socket_path = "unix://$SOCKET" } }
}
EOF
"$SPIRE/spire-agent" run -config "$W/agent.conf" >"$W/agent.log" 2>&1 &
AG=$!
sleep 5
kill -0 $AG 2>/dev/null && pass "agent started before the server keeps running" || { fail "agent ended without a server"; tail -3 "$W/agent.log"; exit 1; }
"$SPIRE/spire-server" run -config "$W/server.conf" >"$W/server.log" 2>&1 &
SV=$!
wait_for srv healthcheck || { tail -5 "$W/server.log"; exit 1; }
wait_for test -S "$W/sock/agent.sock" || { tail -5 "$W/agent.log"; exit 1; }
PARENT=$(srv agent list | sed -n 's/^SPIFFE ID *: *//p' | head -1)
case $PARENT in spiffe://$TD/spire/agent/x509pop/*) pass "agent attested with its certificate; it knew the trust root before the server ran" ;; *) fail "agent id ($PARENT)" ;; esac
if srv bundle show | openssl x509 -noout -subject 2>/dev/null | grep -q "zero trust root"; then pass "the server's bundle is the root made before it started"; else fail "bundle is not the root"; fi

# 3. Gateway as a host process with the Docker driver and the agent's socket.
cat > "$W/cfg/openshell/gateway.toml" <<EOF
[openshell]
version = 2

[openshell.gateway]
compute_driver = "docker"
policy_validation_failure_mode = "fail_closed"

[openshell.drivers.docker]
socket_path = "$SOCKET"
provider_spiffe_workload_api_socket = "$W/sock/agent.sock"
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

kill $AG $SV; wait $AG $SV 2>/dev/null
"$SPIRE/spire-agent" run -config "$W/agent.conf" >>"$W/agent.log" 2>&1 &
AG=$!
sleep 3
"$SPIRE/spire-server" run -config "$W/server.conf" >>"$W/server.log" 2>&1 &
SV=$!
wait_for srv healthcheck
check "server and agent restarted (agent first): sandbox b still gets its token" "$(until_status id-b 200)" 200

echo "--- zero-cp decisions (last 3)"; tail -3 "$W/decisions.jsonl"
exit $FAILED
