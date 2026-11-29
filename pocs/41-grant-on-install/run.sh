#!/usr/bin/env bash
# PoC 41 (#196): does a sandbox on the INSTALLED setup (zero install --identity)
# get a token for its identity? Per installed runtime: one throwaway sandbox,
# one entry at the installed SPIRE server, the PoC 09 zero-cp as token endpoint.
# Usage: [IMAGE=<image with curl>] [KEEP=<dir>] run.sh
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
IMAGE=${IMAGE:-ghcr.io/breee/z3r0-dev@sha256:a6d406ae281bd0065f873b77a3521316f0d687df4cde3465298dc3163dfcf1af}
SPIRE=/usr/local/lib/zero/spire-1.12.4/spire-server
ID=${XDG_STATE_HOME:-$HOME/.local/state}/zero/identity
TD=openshell.local
URL=http://host.openshell.internal:18090
W=$(mktemp -d "${TMPDIR:-$HOME/.cache}/poc41.XXXXXX")
FAILED=0
ENTRIES=""

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got $2, want $3)"; fi; }
srv() { "$SPIRE" "$@" -socketPath "$ID/api.sock"; }
gw() { case $1 in podman) echo openshell ;; docker-rootless) echo openshell-docker ;; docker) echo openshell-docker-root ;; esac; }
O() { openshell --gateway "$(gw "$1")" "${@:2}"; }
status() { O "$1" sandbox exec --name "p41-${1%%-*}" -- curl -s -m 30 -o /dev/null -w '%{http_code}' "${@:2}"; }
until_status() { for _ in $(seq 30); do [ "$(status "$1" $URL/protected)" = "$2" ] && break; sleep 2; done; status "$1" $URL/protected; }

cleanup() {
    kill "${CP:-}" 2>/dev/null
    for e in $ENTRIES; do srv entry delete -entryID "$e" >/dev/null 2>&1; done
    for rt in $RTS; do
        O "$rt" sandbox delete "p41-${rt%%-*}" >/dev/null 2>&1
        for _ in 1 2 3 4 5; do O "$rt" provider delete zero-id-poc >/dev/null 2>&1 && break; sleep 2; done
    done
    [ -n "${KEEP:-}" ] && mkdir -p "$KEEP" && cp "$W"/*.jsonl "$W"/*.log "$KEEP" 2>/dev/null
    rm -rf "$W"
}
trap cleanup EXIT

RTS=$(cat /var/lib/zero/runtimes)
[ -f /var/lib/zero/identity/on ] || { echo "identity part is off: sudo zero install --identity"; exit 1; }
srv healthcheck >/dev/null || { echo "identity server not running"; exit 1; }

go build -o "$W/zero-cp" "$ROOT/pocs/09-zero-cp/zero-cp" || exit 1
srv bundle show -format spiffe > "$W/jwks.json"
: > "$W/allow.txt"
"$W/zero-cp" -addr 127.0.0.1:18090 -jwks "$W/jwks.json" -audience zero-cp -allow "$W/allow.txt" -log "$W/decisions.jsonl" &
CP=$!

for rt in $RTS; do
    O "$rt" profile import --file "$ROOT/pocs/40-local-workload-identity/profile.yaml" >/dev/null 2>&1
    O "$rt" provider create --name zero-id-poc --type zero-id-poc --runtime-credentials >/dev/null || { fail "$rt: provider"; continue; }
    O "$rt" sandbox create --name "p41-${rt%%-*}" --from "$IMAGE" --provider zero-id-poc --detach >>"$W/create.log" 2>&1 || { fail "$rt: sandbox create"; tail -3 "$W/create.log"; continue; }
    sleep 10
    sid=$(O "$rt" sandbox get "p41-${rt%%-*}" --output json | jq -r .id)
    check "$rt: sandbox without an entry fails closed" "$(status "$rt" $URL/protected)" 502
    parent=spiffe://$TD/spire/agent/x509pop/$(openssl x509 -in "$ID/agent-$rt.crt" -outform DER | sha1sum | cut -d' ' -f1)
    case $rt in podman) sel=docker:label:openshell.managed:true ;; *) sel=docker:label:openshell.ai/managed-by:openshell ;; esac
    e=$(srv entry create -output json -parentID "$parent" -spiffeID "spiffe://$TD/openshell/sandbox/$sid" -jwtSVIDTTL 60 \
        -selector "$sel" -selector "docker:label:openshell.ai/sandbox-id:$sid" | jq -r '.results[0].entry.id // .id // empty')
    ENTRIES="$ENTRIES $e"
    echo "spiffe://$TD/openshell/sandbox/$sid" >> "$W/allow.txt"
    check "$rt: token granted for the sandbox's identity" "$(until_status "$rt" 200)" 200
    if grep -q "\"decision\":\"allow\".*sandbox/$sid" "$W/decisions.jsonl"; then pass "$rt: token endpoint saw spiffe://$TD/openshell/sandbox/$sid"; else fail "$rt: token endpoint did not see the sandbox"; fi
    seen=$(O "$rt" sandbox exec --name "p41-${rt%%-*}" -- sh -c 'env | grep -c zerocp-test; ls /spiffe-workload-api 2>/dev/null | wc -l' | paste -sd+ | bc)
    check "$rt: agent sees neither the token nor the identity socket" "$seen" 0
    srv entry delete -entryID "$e" >/dev/null
    check "$rt: entry removed, request fails closed" "$(until_status "$rt" 502)" 502
done

echo "--- decisions (last 4)"; tail -4 "$W/decisions.jsonl"
[ $FAILED = 0 ] && echo "ALL PASS"
exit $FAILED
