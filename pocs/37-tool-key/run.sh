#!/usr/bin/env bash
# PoC 37 (#178): MCP tools through agentgateway without SPIRE.
# A sandbox proves who it is with a key it never sees: OpenShell holds the key and puts it in on the way to the gateway.
# Needs: podman, openshell (gateway "openshell"), glab (logged in to FORGE_HOST), go, jq.
# Usage: [FORGE_HOST=gitlab.com] [PROJECT_A=<group/project>] [PROJECT_B=<group/project>] [IMAGE=<image with curl>] [KEEP=<dir>] run.sh
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
HERE=$ROOT/pocs/37-tool-key
HOST=${FORGE_HOST:-gitlab.com}
PA=${PROJECT_A:-corewire/technology-and-research/developer}
PB=${PROJECT_B:-corewire/technology-and-research/developer2}
IMAGE=${IMAGE:-localhost/z3r0-dev:test}
AGIMG=ghcr.io/agentgateway/agentgateway@sha256:460dda874be2dfa95fa5713c1f46f26079dce78df576008df704e54a59d5780d # v1.7.0
O="openshell --gateway openshell"
URL=http://host.openshell.internal:18091/mcp
W=$(mktemp -d)
FAILED=0

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got $2, want $3)"; fi; }
has() { if printf '%s' "$2" | grep -q -- "$3"; then pass "$1"; else fail "$1 (no '$3' in: $(printf '%s' "$2" | head -c 300))"; fi; }
hasnot() { if printf '%s' "$2" | grep -q -- "$3"; then fail "$1 (found '$3')"; else pass "$1"; fi; }

# mcp SANDBOX METHOD PARAMS [BEARER]: initialize a session, then send one request; prints the response.
# BEARER defaults to the placeholder the sandbox holds.
mcp() {
    $O sandbox exec --name "$1" -- sh -c '
b=${3:-$POC37_TOOL_KEY}
h0="authorization: Bearer $b"; h1="content-type: application/json"; h2="accept: application/json, text/event-stream"
sid=$(curl -s -m 30 -D- -o /dev/null -H "$h0" -H "$h1" -H "$h2" -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2025-06-18\",\"capabilities\":{},\"clientInfo\":{\"name\":\"poc\",\"version\":\"0\"}}}" '$URL' | sed -n "s/^mcp-session-id: //Ip" | tr -d "\r")
[ -n "$sid" ] || { echo "no session"; exit 0; }
curl -s -m 30 -o /dev/null -H "$h0" -H "$h1" -H "$h2" -H "mcp-session-id: $sid" -d "{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}" '$URL'
curl -s -m 60 -H "$h0" -H "$h1" -H "$h2" -H "mcp-session-id: $sid" -d "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"$1\",\"params\":$2}" '$URL'
' sh "$2" "$3" "${4:-}"
}
call() { mcp "$1" tools/call "{\"name\":\"$2\",\"arguments\":$3}"; }
names() { mcp "$1" tools/list '{}' | grep -o '"name":"[a-z_]*"' | cut -d'"' -f4 | sort | tr '\n' ' ' | sed 's/ $//'; }
# denied LABEL SANDBOX TOOL ARGS: the call returns an error and the gateway log has one more denial for this tool
denied() {
    local before out after
    before=$(podman logs poc37-gateway 2>&1 | grep -c "authorization denied for tool: $3")
    out=$(call "$2" "$3" "$4")
    after=$(podman logs poc37-gateway 2>&1 | grep -c "authorization denied for tool: $3")
    if printf %s "$out" | grep -q '"error"' && ! printf %s "$out" | grep -q '"result"' && [ "$after" = $((before + 1)) ]; then
        pass "$1"
    else
        fail "$1 (denials in the gateway log $before -> $after, response: $(printf %s "$out" | head -c 300))"
    fi
}
want() { tr -s ' \n' '\n\n' | sort | tr '\n' ' ' | sed 's/^ //; s/ $//'; }
hostcode() { curl -s -o /dev/null -w '%{http_code}' -X POST -H 'content-type: application/json' "$@" -d '{}' 127.0.0.1:18091/mcp; }

# what zero does on `zero up`: a token for the workspace's projects, usable for MCP, kept outside the sandbox
mint() {
    local pid out
    pid=$(glab api "projects/$(printf %s "$2" | jq -sRr @uri)" --hostname "$HOST" | jq -r .id) || return 1
    out=$(jq -n --arg n "zero-poc37-$1" --argjson p "$pid" '{name: $n, expires_at: (now + 86400 | strftime("%Y-%m-%d")),
        granular_scopes: [{access: "selected_memberships", permissions: ["read_project", "read_code", "download_code"], project_ids: [$p]},
                          {access: "user", permissions: ["execute_mcp_tool"]}]}' |
        glab api -X POST /user/personal_access_tokens -H 'Content-Type: application/json' --input - --hostname "$HOST") || return 1
    printf %s "$out" | jq -r .id >> "$W/tokids"
    printf %s "$out" | jq -r .token
}
# session NAME PROJECT TOOLS: tool key held by OpenShell, token and tool list held by the authz server (zero-cp's part)
session() {
    local key dir
    key=$(head -c 32 /dev/urandom | basenc --base64url -w0)
    POC37_TOOL_KEY=$key $O provider create --name "poc37-$1-tools" --type poc37-tool-key --credential POC37_TOOL_KEY >/dev/null || return 1
    dir=$W/sessions/$(printf %s "$key" | sha256sum | cut -d' ' -f1)
    (umask 077; mkdir "$dir"; echo "poc37-$1" > "$dir/name"; mint "$1" "$2" > "$dir/token"; echo "$3" > "$dir/tools"; printf %s "$key" > "$W/key-$1")
    [ -s "$dir/token" ] || return 1
    eval "DIR_$1=$dir"
    sed "s/PROVIDER/poc37-$1-tools/" "$HERE/policy.yaml" > "$W/policy-$1.yaml"
    $O sandbox create --name "poc37-$1" --from "$IMAGE" --policy "$W/policy-$1.yaml" --provider "poc37-$1-tools" --detach >/dev/null
}

cleanup() {
    kill "${AUTHZ:-}" 2>/dev/null
    podman logs poc37-gateway >> "$W/gateway.log" 2>&1
    podman rm -f poc37-gateway >/dev/null 2>&1
    for id in $(cat "$W/tokids" 2>/dev/null); do glab api -X DELETE "/personal_access_tokens/$id" --hostname "$HOST" >/dev/null 2>&1; done
    $O sandbox delete poc37-a poc37-b poc37-c >/dev/null 2>&1
    sleep 2
    $O provider delete poc37-a-tools >/dev/null 2>&1; $O provider delete poc37-b-tools >/dev/null 2>&1
    $O profile delete poc37-tool-key >/dev/null 2>&1
    [ -n "${KEEP:-}" ] && { rm -rf "$W/sessions" "$W"/key-*; cp -r "$W" "$KEEP"; }
    rm -rf "$W"
}
trap cleanup EXIT

(cd "$HERE/authz" && go build -o "$W/authz" .) || exit 1
mkdir "$W/sessions"
"$W/authz" -addr 127.0.0.1:18090 -sessions "$W/sessions" -log "$W/decisions.jsonl" &
AUTHZ=$!
sed "s#MCPURL#https://$HOST/api/v4/mcp#" "$HERE/gateway.yaml" > "$W/gateway.yaml"
podman rm -f poc37-gateway >/dev/null 2>&1
podman run -d --name poc37-gateway --network host --user 0 -v "$W:/w" "$AGIMG" -f /w/gateway.yaml >/dev/null || exit 1

$O profile import -f "$HERE/profile.yaml" >/dev/null 2>&1
OVERRIDE="get_project list_commits"
session a "$PA" "$OVERRIDE" || { echo "session a failed"; exit 1; }
session b "$PB" "$(cat "$ROOT/pocs/15-gitlab-mcp/default-tools.txt")" || { echo "session b failed"; exit 1; }
# workspace c: addition off (no provider, no rule for the gateway)
sed '/^network_policies:/,$d' "$HERE/policy.yaml" > "$W/policy-c.yaml"; echo "network_policies: {}" >> "$W/policy-c.yaml"
$O sandbox create --name poc37-c --from "$IMAGE" --policy "$W/policy-c.yaml" --detach >/dev/null || exit 1
sleep 12
$O sandbox provider status --wait poc37-a poc37-a-tools >/dev/null 2>&1
$O sandbox provider status --wait poc37-b poc37-b-tools >/dev/null 2>&1
KEYA=$(cat "$W/key-a"); TOKA=$(cat "$DIR_a/token")
PAJ="{\"project_id\":\"$PA\"}"; PBJ="{\"project_id\":\"$PB\"}"

echo "--- identity: a key the sandbox never sees"
PHA=$($O sandbox exec --name poc37-a -- sh -c 'printf %s "$POC37_TOOL_KEY"')
PHB=$($O sandbox exec --name poc37-b -- sh -c 'printf %s "$POC37_TOOL_KEY"')
has "a: holds a placeholder, not the key" "$PHA" '^openshell:resolve'
[ "$PHA" != "$KEYA" ] && [ "$PHA" != "$PHB" ] && pass "a: placeholder is neither the key nor b's placeholder" || fail "a: placeholder equals the key or b's placeholder"
FOUND=$(printf %s "$KEYA" | $O sandbox exec --name poc37-a -- sh -c \
    'k=$(cat); n=0; for f in /proc/[0-9]*/environ; do grep -qaF "$k" "$f" 2>/dev/null && n=$((n+1)); done; grep -rsqF "$k" /tmp /sandbox /etc 2>/dev/null && n=$((n+1)); echo "found:$n"' 2>/dev/null)
has "a: the key is in no process environment and no file of the sandbox" "$FOUND" 'found:0'

echo "--- tools per sandbox through one gateway"
check "a: tools/list is exactly a's list" "$(names poc37-a)" "$(echo "$OVERRIDE" | want)"
check "b: same gateway, tools/list is exactly the default list" "$(names poc37-b)" "$(want < "$ROOT/pocs/15-gitlab-mcp/default-tools.txt")"
RA=$(call poc37-a get_project "$PAJ")
has "a: get_project on a's project" "$RA" "${PA##*/}"
hasnot "a: get_project is no error" "$RA" '"isError":true'
has "a: listed tool works (list_commits)" "$(call poc37-a list_commits "$PAJ")" 'gid://gitlab/Commit/'
denied "a: tool outside the list refused by the gateway (list_branches)" poc37-a list_branches "{\"id\":\"$PA\"}"
denied "a: write tool refused by the gateway (save_note)" poc37-a save_note "$PAJ"
has "a: b's project refused by GitLab (a's token)" "$(call poc37-a get_project "$PBJ")" 'Access denied'
RB=$(call poc37-b get_project "$PBJ")
has "b: get_project on b's project (b's token)" "$RB" "${PB##*/}"
has "b: a's project refused by GitLab (b's token)" "$(call poc37-b get_project "$PAJ")" 'Access denied'

echo "--- who is refused"
check "no key (host): refused" "$(hostcode)" 403
check "made-up key (host): refused" "$(hostcode -H 'authorization: Bearer made-up')" 403
check "a's placeholder used outside the sandbox (host): refused" "$(hostcode -H "authorization: Bearer $PHA")" 403
check "GitLab token as identity at the gateway: refused" "$(hostcode -H "authorization: Bearer $TOKA")" 403
has "a's placeholder used from sandbox b: no session" "$(mcp poc37-b tools/list '{}' "$PHA")" 'no session'
has "made-up key from sandbox a: no session" "$(mcp poc37-a tools/list '{}' made-up)" 'no session'
SEEN=$($O sandbox exec --name poc37-a -- sh -c \
    'env; curl -s -m 30 -D- -X POST -H "authorization: Bearer $POC37_TOOL_KEY" -H "content-type: application/json" -d "{}" '$URL'; grep -rs "glpat-" /tmp /sandbox /proc/[0-9]*/environ' | grep -c 'glpat-')
check "a: no GitLab token in the sandbox (env, files, response)" "$SEEN" 0
hasnot "a: tool results carry no token" "$RA" 'glpat-'
check "a: GitLab not reachable from the sandbox directly" \
    "$($O sandbox exec --name poc37-a -- sh -c "curl -s -m 10 -o /dev/null -w '%{http_code}' https://$HOST/api/v4/mcp" 2>/dev/null | tail -c 3)" 000
check "a: authz server not reachable from the sandbox" \
    "$($O sandbox exec --name poc37-a -- sh -c "curl -s -m 10 -o /dev/null -w '%{http_code}' http://host.openshell.internal:18090/authz/" 2>/dev/null | tail -c 3)" 000
OFF=$($O sandbox exec --name poc37-c -- sh -c "echo sandbox-runs; curl -s -m 10 -o /dev/null -w '%{http_code}' -X POST -H 'content-type: application/json' -d '{}' $URL" 2>/dev/null)
has "c (addition off): sandbox runs" "$OFF" sandbox-runs
hasnot "c (addition off): no answer from the MCP gateway" "$OFF" '200$'
echo "    c got: $(printf %s "$OFF" | tail -c 3)"

echo "--- changes take effect at the next request"
echo get_project > "$DIR_a/tools"
check "a: tool removed from the list: gone at the next request" "$(names poc37-a)" get_project
denied "a: removed tool refused by the gateway" poc37-a list_commits "$PAJ"
: > "$DIR_a/tools"
has "a: empty tool list: tools/list answers with an empty list" "$(mcp poc37-a tools/list '{}')" '"tools":\[\]'
mv "$DIR_a" "$W/ended-a"
has "a: session ended at the authz server: gateway fails closed" "$(mcp poc37-a tools/list '{}')" 'no session'
has "b: still works after a's session ended" "$(call poc37-b get_project "$PBJ")" "${PB##*/}"
mv "$W/ended-a" "$DIR_a"; echo get_project > "$DIR_a/tools"
check "a: session back: works again" "$(names poc37-a)" get_project
# order as in PoC 20: the rule that binds the key goes first, then the provider
$O policy set poc37-a --policy "$W/policy-c.yaml" --wait >/dev/null 2>&1 || fail "a: policy without the gateway rule"
$O sandbox provider detach --wait poc37-a poc37-a-tools >/dev/null 2>&1 || fail "a: provider detach"
has "a: rule and provider removed: no session" "$(mcp poc37-a tools/list '{}')" 'no session'

echo "--- logs"
podman logs poc37-gateway > "$W/gateway.log" 2>&1
grep 'mcp.method.name=tools/call' "$W/gateway.log" | cut -f3- | cut -c1-400 | head -n 3
check "gateway and authz logs carry no GitLab token" "$(cat "$W/gateway.log" "$W/decisions.jsonl" | grep -c 'glpat-')" 0
check "gateway and authz logs carry no tool key" "$(cat "$W/gateway.log" "$W/decisions.jsonl" | grep -cF "$KEYA")" 0
has "authz log names the session per decision" "$(cat "$W/decisions.jsonl")" '"session":"poc37-a"'
tail -n 3 "$W/decisions.jsonl" | cut -c1-300
exit $FAILED
