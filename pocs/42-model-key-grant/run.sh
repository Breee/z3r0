#!/usr/bin/env bash
# PoC 42 (#196): the model proxy key from a token grant instead of a key stored
# in OpenShell. On the installed setup (zero install --identity, model proxy
# running): per runtime one throwaway sandbox created WITHOUT a provider, as
# zero does; the provider with the grant is attached to the running sandbox.
# Usage: [IMAGE=<image with curl>] [KEEP=<dir>] run.sh
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
HERE=$ROOT/pocs/42-model-key-grant
IMAGE=${IMAGE:-ghcr.io/breee/z3r0-dev@sha256:a6d406ae281bd0065f873b77a3521316f0d687df4cde3465298dc3163dfcf1af}
SPIRE=/usr/local/lib/zero/spire-1.12.4/spire-server
STATE=${XDG_STATE_HOME:-$HOME/.local/state}/zero
ID=$STATE/identity
TD=openshell.local
PROXY=http://127.0.0.1:18096
URL=http://host.openshell.internal:18096
P=zero-model-grant-poc
W=$(mktemp -d "${TMPDIR:-$HOME/.cache}/poc42.XXXXXX")
FAILED=0
ENTRIES=""

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got $2, want $3)"; fi; }
srv() { "$SPIRE" "$@" -socketPath "$ID/api.sock"; }
gw() { case $1 in podman) echo openshell ;; docker-rootless) echo openshell-docker ;; docker) echo openshell-docker-root ;; esac; }
O() { openshell --gateway "$(gw "$1")" "${@:2}"; }
sb() { echo "p42-${1%%-*}"; }
status() { O "$1" sandbox exec --name "$(sb "$1")" -- curl -s -m 30 -o /dev/null -w '%{http_code}' "${@:2}"; }
until_status() { for _ in $(seq 30); do [ "$(status "$1" "${@:3}")" = "$2" ] && break; sleep 2; done; status "$1" "${@:3}"; }
admin() { curl -s -m 20 -H "Authorization: Bearer $MASTER" -H 'content-type: application/json' "$@"; }

cleanup() {
    kill "${CP:-}" 2>/dev/null
    for e in $ENTRIES; do srv entry delete -entryID "$e" >/dev/null 2>&1; done
    for rt in $RTS; do
        admin -X POST "$PROXY/key/delete" -d "{\"key_aliases\":[\"poc42-$rt\"]}" >/dev/null
        O "$rt" sandbox delete "$(sb "$rt")" >/dev/null 2>&1
        for _ in 1 2 3 4 5; do O "$rt" provider delete $P >/dev/null 2>&1 && break; sleep 2; done
        O "$rt" profile delete $P >/dev/null 2>&1
    done
    [ -n "${KEEP:-}" ] && mkdir -p "$KEEP" && cp "$W"/*.jsonl "$W"/*.log "$KEEP" 2>/dev/null
    rm -rf "$W"
}
trap cleanup EXIT

RTS=$(cat /var/lib/zero/runtimes)
[ -f /var/lib/zero/identity/on ] || { echo "identity part is off: sudo zero install --identity"; exit 1; }
srv healthcheck >/dev/null || { echo "identity server not running"; exit 1; }
MASTER=$(cat "$STATE/parts/models.key") || exit 1
[ "$(curl -s -m 10 -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $MASTER" $PROXY/v1/models)" = 200 ] || { echo "model proxy not running"; exit 1; }

go build -o "$W/zero-cp" "$ROOT/pocs/09-zero-cp/zero-cp" || exit 1
srv bundle show -format spiffe > "$W/jwks.json"
mkdir "$W/keys"; : > "$W/allow.txt"
"$W/zero-cp" -addr 127.0.0.1:18090 -jwks "$W/jwks.json" -audience zero-cp -allow "$W/allow.txt" -keys "$W/keys" -log "$W/decisions.jsonl" &
CP=$!

for rt in $RTS; do
    n=$(sb "$rt")
    O "$rt" sandbox create --name "$n" --from "$IMAGE" --detach >>"$W/create.log" 2>&1 || { fail "$rt: sandbox create"; tail -3 "$W/create.log"; continue; }
    sleep 10
    sid=$(O "$rt" sandbox get "$n" --output json | jq -r .id)
    parent=spiffe://$TD/spire/agent/x509pop/$(openssl x509 -in "$ID/agent-$rt.crt" -outform DER | sha1sum | cut -d' ' -f1)
    case $rt in podman) sel=docker:label:openshell.managed:true ;; *) sel=docker:label:openshell.ai/managed-by:openshell ;; esac
    e=$(srv entry create -output json -parentID "$parent" -spiffeID "spiffe://$TD/openshell/sandbox/$sid" -jwtSVIDTTL 60 \
        -selector "$sel" -selector "docker:label:openshell.ai/sandbox-id:$sid" | jq -r '.results[0].entry.id // .id // empty')
    ENTRIES="$ENTRIES $e"
    echo "spiffe://$TD/openshell/sandbox/$sid" >> "$W/allow.txt"
    key=$(admin -X POST "$PROXY/key/generate" -d "{\"key_alias\":\"poc42-$rt\",\"duration\":\"15m\"}" | jq -r .key)
    case $key in sk-*) ;; *) fail "$rt: no proxy key"; continue ;; esac
    printf %s "$key" > "$W/keys/$sid"

    check "$rt: before the provider is attached the proxy is closed" "$(status "$rt" $URL/v1/models)" 000
    O "$rt" profile import --file "$HERE/profile.yaml" >>"$W/create.log" 2>&1
    O "$rt" provider create --name $P --type $P --runtime-credentials >>"$W/create.log" 2>&1 || { fail "$rt: provider"; tail -3 "$W/create.log"; continue; }
    O "$rt" sandbox provider attach "$n" $P >>"$W/create.log" 2>&1 || { fail "$rt: attach to the running sandbox"; tail -3 "$W/create.log"; continue; }
    O "$rt" sandbox provider status --wait "$n" $P >>"$W/create.log" 2>&1
    check "$rt: attached to the running sandbox, model list without any key in the sandbox" "$(until_status "$rt" 200 $URL/v1/models)" 200
    check "$rt: a key the agent sends itself is replaced" "$(status "$rt" -H 'Authorization: Bearer sk-made-up' $URL/v1/models)" 200
    check "$rt: path outside the profile's rules is closed" "$(status "$rt" $URL/key/list)" 403
    if grep -q "\"decision\":\"allow\".*sandbox/$sid" "$W/decisions.jsonl"; then pass "$rt: token endpoint granted to spiffe://$TD/openshell/sandbox/$sid"; else fail "$rt: token endpoint did not see the sandbox"; fi
    seen=$(printf %s "$key" | O "$rt" sandbox exec --name "$n" -- sh -c 'k=$(cat); n=0; for f in /proc/[0-9]*/environ; do grep -qaF "$k" "$f" 2>/dev/null && n=$((n+1)); done; grep -rlF "$k" /tmp /sandbox /etc 2>/dev/null | wc -l; echo $n; env | grep -c openshell:resolve' | paste -sd+ | bc)
    check "$rt: key and placeholder in no environment or file of the sandbox" "$seen" 0
    rm "$W/keys/$sid"
    check "$rt: key withdrawn at the token endpoint, next request fails closed" "$(until_status "$rt" 502 $URL/v1/models)" 502
    printf %s "$key" > "$W/keys/$sid"
    check "$rt: key back, works again" "$(until_status "$rt" 200 $URL/v1/models)" 200
    srv entry delete -entryID "$e" >/dev/null
    check "$rt: entry removed, request fails closed" "$(until_status "$rt" 502 $URL/v1/models)" 502
    O "$rt" sandbox provider detach --wait "$n" $P >>"$W/create.log" 2>&1
    check "$rt: provider detached, proxy closed again" "$(until_status "$rt" 000 $URL/v1/models)" 000
done

echo "--- decisions (last 4)"; tail -4 "$W/decisions.jsonl"
[ $FAILED = 0 ] && echo "ALL PASS"
exit $FAILED
