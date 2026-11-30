#!/usr/bin/env bash
# PoC 44 (#199): git fetch and push through a gate that holds the forge token.
# The sandbox has no forge credential; the supervisor names the sandbox toward
# the gate with a token granted to its identity. The gate (PoC 09 zero-cp, /git/)
# serves only the workspace's repos and adds the token toward the forge.
# Runs on the installed setup (zero install --identity).
# Usage: [PROJECT=<path>] [OTHER=<path>] [FORGE_HOST=gitlab.com] [IMAGE=...] [KEEP=<dir>] run.sh
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
HERE=$ROOT/pocs/44-git-through-gate
IMAGE=${IMAGE:-ghcr.io/breee/z3r0-dev@sha256:a6d406ae281bd0065f873b77a3521316f0d687df4cde3465298dc3163dfcf1af}
HOST=${FORGE_HOST:-gitlab.com}
PROJECT=${PROJECT:-corewire/technology-and-research/developer}
OTHER=${OTHER:-corewire/technology-and-research/developer2}
SPIRE=/usr/local/lib/zero/spire-1.12.4/spire-server
ID=${XDG_STATE_HOME:-$HOME/.local/state}/zero/identity
TD=openshell.local
W=$(mktemp -d "${TMPDIR:-$HOME/.cache}/poc44.XXXXXX")
FAILED=0
ENTRIES=""
P=zero-git-gate-poc
GATE=http://host.openshell.internal:18090/git
BRANCH=zero/poc44-$$

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got $2, want $3)"; fi; }
srv() { "$SPIRE" "$@" -socketPath "$ID/api.sock"; }
gw() { case $1 in podman) echo openshell ;; docker-rootless) echo openshell-docker ;; docker) echo openshell-docker-root ;; esac; }
O() { openshell --gateway "$(gw "$1")" "${@:2}"; }
sb() { echo "p44-${1%%-*}"; }
ex() { O "$1" sandbox exec --name "$(sb "$1")" -- "${@:2}"; }
status() { ex "$1" curl -s -m 30 -o /dev/null -w '%{http_code}' "${@:2}"; }
until_status() { for _ in $(seq 30); do [ "$(status "$1" "${@:3}")" = "$2" ] && break; sleep 2; done; status "$1" "${@:3}"; }

cleanup() {
    kill ${CP:-} 2>/dev/null
    for e in $ENTRIES; do srv entry delete -entryID "$e" >/dev/null 2>&1; done
    [ -n "${TOKID:-}" ] && glab api -X DELETE "/personal_access_tokens/$TOKID" --hostname "$HOST" >/dev/null 2>&1
    for rt in $RTS; do
        git push -q "git@$HOST:$PROJECT.git" ":$BRANCH-${rt%%-*}" >/dev/null 2>&1
        O "$rt" sandbox delete "$(sb "$rt")" >/dev/null 2>&1
        for _ in 1 2 3 4 5; do O "$rt" provider delete $P >/dev/null 2>&1 && break; sleep 2; done
        O "$rt" profile delete $P >/dev/null 2>&1
    done
    [ -n "${KEEP:-}" ] && mkdir -p "$KEEP" && cp "$W"/*.jsonl "$W"/*.log "$KEEP" 2>/dev/null
    rm -rf "$W"
}
trap cleanup EXIT

RTS=${RTS:-$(cat /var/lib/zero/runtimes)}
[ -f /var/lib/zero/identity/on ] || { echo "identity part is off: sudo zero install --identity"; exit 1; }
srv healthcheck >/dev/null || { echo "identity server not running"; exit 1; }

pid=$(glab api "projects/$(printf %s "$PROJECT" | jq -sRr @uri)" --hostname "$HOST" | jq -r .id) || exit 1
out=$(jq -n --argjson p "$pid" '{name: "zero-poc44", expires_at: (now + 86400 | strftime("%Y-%m-%d")),
    granular_scopes: [{access: "selected_memberships", permissions: ["read_project", "read_code", "download_code", "push_code"], project_ids: [$p]}]}' |
    glab api -X POST /user/personal_access_tokens -H 'Content-Type: application/json' --input - --hostname "$HOST") || exit 1
TOKID=$(printf %s "$out" | jq -r .id); TOKEN=$(printf %s "$out" | jq -r .token)
case $TOKEN in glpat-*) ;; *) echo "no token"; exit 1 ;; esac

go build -o "$W/zero-cp" "$ROOT/pocs/09-zero-cp/zero-cp" || exit 1
srv bundle show -format spiffe > "$W/jwks.json"
mkdir "$W/git"; : > "$W/allow.txt"
"$W/zero-cp" -addr 127.0.0.1:18090 -jwks "$W/jwks.json" -audience zero-cp -allow "$W/allow.txt" \
    -git "$W/git" -git-upstream "https://$HOST" -log "$W/decisions.jsonl" &
CP=$!

for rt in $RTS; do
    n=$(sb "$rt"); b=$BRANCH-${rt%%-*}
    O "$rt" sandbox create --name "$n" --from "$IMAGE" --detach >>"$W/create.log" 2>&1 || { fail "$rt: sandbox create"; tail -n 3 "$W/create.log"; continue; }
    sleep 10
    sid=$(O "$rt" sandbox get "$n" --output json | jq -r .id)
    parent=spiffe://$TD/spire/agent/x509pop/$(openssl x509 -in "$ID/agent-$rt.crt" -outform DER | sha1sum | cut -d' ' -f1)
    case $rt in podman) sel=docker:label:openshell.managed:true ;; *) sel=docker:label:openshell.ai/managed-by:openshell ;; esac
    e=$(srv entry create -output json -parentID "$parent" -spiffeID "spiffe://$TD/openshell/sandbox/$sid" -jwtSVIDTTL 60 \
        -selector "$sel" -selector "docker:label:openshell.ai/sandbox-id:$sid" | jq -r '.results[0].entry.id // .id // empty')
    ENTRIES="$ENTRIES $e"
    echo "spiffe://$TD/openshell/sandbox/$sid" >> "$W/allow.txt"
    mkdir "$W/git/$sid"; printf %s "$TOKEN" > "$W/git/$sid/token"; printf '/%s.git\n' "$PROJECT" > "$W/git/$sid/repos"

    refs="$GATE/$PROJECT.git/info/refs?service=git-upload-pack"
    check "$rt: before the provider the gate is closed" "$(status "$rt" "$refs")" 000
    check "$rt: the forge itself is closed" "$(status "$rt" "https://$HOST/$PROJECT.git/info/refs?service=git-upload-pack")" 000
    O "$rt" profile import --file "$HERE/profile.yaml" >>"$W/create.log" 2>&1
    O "$rt" provider create --name $P --type $P --runtime-credentials >>"$W/create.log" 2>&1 &&
        O "$rt" sandbox provider attach "$n" $P >>"$W/create.log" 2>&1 || { fail "$rt: provider"; tail -n 3 "$W/create.log"; continue; }
    O "$rt" sandbox provider status --wait "$n" $P >>"$W/create.log" 2>&1

    check "$rt: refs of the workspace's repo through the gate, no credential in the sandbox" "$(until_status "$rt" 200 "$refs")" 200
    check "$rt: repo outside the workspace is refused" "$(status "$rt" "$GATE/$OTHER.git/info/refs?service=git-upload-pack")" 403
    check "$rt: path that is no git operation is refused" "$(status "$rt" "$GATE/$PROJECT.git/HEAD")" 403
    check "$rt: forge API through the gate is refused" "$(status "$rt" "$GATE/api/v4/projects/$pid")" 403
    check "$rt: without the sandbox's identity (from the host) the gate refuses" "$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:18090/git/$PROJECT.git/info/refs?service=git-upload-pack")" 401

    out=$(ex "$rt" sh -c "cd /tmp && rm -rf c && git clone -q $GATE/$PROJECT.git c 2>&1 && cd c && git log -1 --format=%H && git fetch -q origin 2>&1 && echo fetched" 2>&1)
    case $out in *fetched*) pass "$rt: git clone and fetch through the gate" ;; *) fail "$rt: clone/fetch: $(printf %s "$out" | tail -n 2 | cut -c1-200)" ;; esac
    out=$(ex "$rt" sh -c "cd /tmp/c && git -c user.name=poc44 -c user.email=poc44@example.invalid commit -q --allow-empty -m 'poc44 probe' && git push -q -o ci.skip origin HEAD:refs/heads/$b 2>&1 && git rev-parse HEAD" 2>&1)
    sha=$(printf %s "$out" | tail -n 1)
    got=$(git ls-remote "git@$HOST:$PROJECT.git" "refs/heads/$b" 2>/dev/null | cut -f1)
    if [ -n "$got" ] && [ "$got" = "$sha" ]; then pass "$rt: git push through the gate reached the forge"; else fail "$rt: push: $(printf %s "$out" | tail -n 2 | cut -c1-200)"; fi
    out=$(ex "$rt" sh -c "cd /tmp && git clone -q $GATE/$OTHER.git o 2>&1; echo rc=\$?" 2>&1)
    case $out in *rc=0*) fail "$rt: clone of a repo outside the workspace worked" ;; *) pass "$rt: git clone of a repo outside the workspace fails" ;; esac

    seen=$(printf %s "$TOKEN" | ex "$rt" sh -c 'k=$(cat); n=0; for f in /proc/[0-9]*/environ; do grep -qaF "$k" "$f" 2>/dev/null && n=$((n+1)); done; n=$((n+$(grep -rlF "$k" /tmp /sandbox /etc 2>/dev/null | wc -l)+$(env | grep -c openshell:resolve)+$(grep -c "@" /tmp/c/.git/config))); echo $n')
    check "$rt: forge token and placeholder in no environment or file of the sandbox" "$seen" 0
    if grep -q "\"decision\":\"allow\".*git: POST .*git-upload-pack.*sandbox/$sid\|sandbox/$sid.*git: POST .*git-upload-pack" "$W/decisions.jsonl"; then pass "$rt: gate log names the sandbox's identity per git request"; else fail "$rt: gate log has no git line for the sandbox"; fi

    srv entry delete -entryID "$e" >/dev/null
    check "$rt: entry removed, git through the gate fails closed" "$(until_status "$rt" 502 "$refs")" 502
done

echo "--- decisions (git, last 4)"; grep '"git: ' "$W/decisions.jsonl" | tail -n 4 | cut -c1-260
[ $FAILED = 0 ] && echo "ALL PASS"
exit $FAILED
