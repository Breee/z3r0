#!/usr/bin/env bash
# PoC 43 (#196): the forge token from a token grant. gitlab.com wants the token
# as Bearer on the API and as Basic for git over HTTPS; a grant injects Bearer
# or a raw header value. Two profiles on the same host, split by endpoint path:
# API paths get Bearer, the project's git paths get a ready "Basic ..." value.
# Runs on the installed setup (zero install --identity).
# Usage: [PROJECT=<path>] [FORGE_HOST=gitlab.com] [IMAGE=...] [KEEP=<dir>] run.sh
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
HERE=$ROOT/pocs/43-forge-token-grant
IMAGE=${IMAGE:-ghcr.io/breee/z3r0-dev@sha256:a6d406ae281bd0065f873b77a3521316f0d687df4cde3465298dc3163dfcf1af}
HOST=${FORGE_HOST:-gitlab.com}
PROJECT=${PROJECT:-corewire/technology-and-research/developer}
SPIRE=/usr/local/lib/zero/spire-1.12.4/spire-server
ID=${XDG_STATE_HOME:-$HOME/.local/state}/zero/identity
TD=openshell.local
W=$(mktemp -d "${TMPDIR:-$HOME/.cache}/poc43.XXXXXX")
FAILED=0
ENTRIES=""
API=https://$HOST/api/v4/projects/$(printf %s "$PROJECT" | jq -sRr @uri)
GIT=https://$HOST/$PROJECT.git

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got $2, want $3)"; fi; }
srv() { "$SPIRE" "$@" -socketPath "$ID/api.sock"; }
gw() { case $1 in podman) echo openshell ;; docker-rootless) echo openshell-docker ;; docker) echo openshell-docker-root ;; esac; }
O() { openshell --gateway "$(gw "$1")" "${@:2}"; }
sb() { echo "p43-${1%%-*}"; }
ex() { O "$1" sandbox exec --name "$(sb "$1")" -- "${@:2}"; }
status() { ex "$1" curl -s -m 30 -o /dev/null -w '%{http_code}' "${@:2}"; }
until_status() { for _ in $(seq 30); do [ "$(status "$1" "${@:3}")" = "$2" ] && break; sleep 2; done; status "$1" "${@:3}"; }

cleanup() {
    kill ${CPS:-} 2>/dev/null
    for e in $ENTRIES; do srv entry delete -entryID "$e" >/dev/null 2>&1; done
    [ -n "${TOKID:-}" ] && glab api -X DELETE "/personal_access_tokens/$TOKID" --hostname "$HOST" >/dev/null 2>&1
    for rt in $RTS; do
        O "$rt" sandbox delete "$(sb "$rt")" >/dev/null 2>&1
        for p in api git; do
            for _ in 1 2 3 4 5; do O "$rt" provider delete zero-forge-grant-poc-$p >/dev/null 2>&1 && break; sleep 2; done
            O "$rt" profile delete zero-forge-grant-poc-$p >/dev/null 2>&1
        done
    done
    [ -n "${KEEP:-}" ] && mkdir -p "$KEEP" && cp "$W"/*.jsonl "$W"/*.log "$KEEP" 2>/dev/null
    rm -rf "$W"
}
trap cleanup EXIT

RTS=${RTS:-$(cat /var/lib/zero/runtimes)}
[ -f /var/lib/zero/identity/on ] || { echo "identity part is off: sudo zero install --identity"; exit 1; }
srv healthcheck >/dev/null || { echo "identity server not running"; exit 1; }

pid=$(glab api "projects/$(printf %s "$PROJECT" | jq -sRr @uri)" --hostname "$HOST" | jq -r .id) || exit 1
API=https://$HOST/api/v4/projects/$pid
out=$(jq -n --argjson p "$pid" '{name: "zero-poc43", expires_at: (now + 86400 | strftime("%Y-%m-%d")),
    granular_scopes: [{access: "selected_memberships", permissions: ["read_project", "read_code", "download_code"], project_ids: [$p]}]}' |
    glab api -X POST /user/personal_access_tokens -H 'Content-Type: application/json' --input - --hostname "$HOST") || exit 1
TOKID=$(printf %s "$out" | jq -r .id); TOKEN=$(printf %s "$out" | jq -r .token)
case $TOKEN in glpat-*) ;; *) echo "no token"; exit 1 ;; esac
BASIC="Basic $(printf 'oauth2:%s' "$TOKEN" | base64 -w0)"

go build -o "$W/zero-cp" "$ROOT/pocs/09-zero-cp/zero-cp" || exit 1
srv bundle show -format spiffe > "$W/jwks.json"
mkdir "$W/api" "$W/git"; : > "$W/allow.txt"
"$W/zero-cp" -addr 127.0.0.1:18090 -jwks "$W/jwks.json" -audience zero-cp -allow "$W/allow.txt" -keys "$W/api" -log "$W/api.jsonl" &
CPS=$!
"$W/zero-cp" -addr 127.0.0.1:18091 -jwks "$W/jwks.json" -audience zero-cp -allow "$W/allow.txt" -keys "$W/git" -log "$W/git.jsonl" &
CPS="$CPS $!"
for p in api git; do sed "s|FORGE_HOST|$HOST|; s|GIT_PATH|/${PROJECT%%/*}/**|" "$HERE/$p.yaml" > "$W/$p.yaml"; done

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
    printf %s "$TOKEN" > "$W/api/$sid"; printf %s "$BASIC" > "$W/git/$sid"

    check "$rt: before the providers the forge is closed" "$(status "$rt" "$API")" 000
    attach() {
        O "$rt" profile import --file "$W/$1.yaml" >>"$W/create.log" 2>&1
        O "$rt" provider create --name zero-forge-grant-poc-$1 --type zero-forge-grant-poc-$1 --runtime-credentials >>"$W/create.log" 2>&1 &&
        O "$rt" sandbox provider attach "$n" zero-forge-grant-poc-$1 >>"$W/create.log" 2>&1 || { fail "$rt: provider $1"; tail -n 3 "$W/create.log"; return 1; }
        O "$rt" sandbox provider status --wait "$n" zero-forge-grant-poc-$1 >>"$W/create.log" 2>&1
    }
    detach() { O "$rt" sandbox provider detach --wait "$n" zero-forge-grant-poc-$1 >>"$W/create.log" 2>&1; O "$rt" provider delete zero-forge-grant-poc-$1 >>"$W/create.log" 2>&1; }

    # API: Bearer from the grant
    attach api || continue
    check "$rt: API answers for the project without a token in the sandbox (Bearer granted)" "$(until_status "$rt" 200 "$API")" 200
    check "$rt: a token the agent sends itself is replaced" "$(status "$rt" -H 'Authorization: Bearer glpat-made-up' "$API")" 200
    check "$rt: path outside the profile is closed" "$(status "$rt" "https://$HOST/explore")" 403
    if grep -q "\"decision\":\"allow\".*sandbox/$sid" "$W/api.jsonl"; then pass "$rt: api token endpoint granted to the sandbox's identity"; else fail "$rt: api token endpoint did not see the sandbox"; fi
    seen=$(printf %s "$TOKEN" | ex "$rt" sh -c 'k=$(cat); n=0; for f in /proc/[0-9]*/environ; do grep -qaF "$k" "$f" 2>/dev/null && n=$((n+1)); done; n=$((n+$(grep -rlF "$k" /tmp /sandbox /etc 2>/dev/null | wc -l)+$(env | grep -c openshell:resolve))); echo $n')
    check "$rt: token and placeholder in no environment or file of the sandbox" "$seen" 0
    detach api

    # git over HTTPS: needs Basic, which a grant cannot carry (caveat C66)
    attach git || continue
    check "$rt: git path with a granted Basic value is refused by the supervisor (502)" "$(until_status "$rt" 502 "$GIT/info/refs?service=git-upload-pack")" 502
    if grep -q "\"decision\":\"allow\".*sandbox/$sid" "$W/git.jsonl"; then pass "$rt: git token endpoint did grant (the refusal is the supervisor's)"; else fail "$rt: git token endpoint did not see the sandbox"; fi
    for _ in 1 2 3 4 5 6; do O "$rt" logs "$n" -n 1000 2>&1 | grep "Token grant failed code=" | tail -n 1 > "$W/grant-$rt.log"; [ -s "$W/grant-$rt.log" ] && break; sleep 3; done
    if grep -q 'code=unclassified.*stage=token_endpoint' "$W/grant-$rt.log"; then pass "$rt: supervisor log: Token grant failed code=unclassified stage=token_endpoint"; else fail "$rt: no grant failure line in the sandbox log"; fi
    detach git

    attach api || continue
    until_status "$rt" 200 "$API" >/dev/null
    srv entry delete -entryID "$e" >/dev/null
    check "$rt: entry removed, API fails closed" "$(until_status "$rt" 502 "$API")" 502
done

echo "--- decisions (last 2 each)"; tail -n 2 "$W/api.jsonl" "$W/git.jsonl"
[ $FAILED = 0 ] && echo "ALL PASS"
exit $FAILED
