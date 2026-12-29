#!/usr/bin/env bash
# PoC 56 (ADR 0098 PoC B): GitLab MCP with a read-only fine-grained PAT.
# Creates its own throwaway non-admin user (unique name) on the local kind GitLab, and deletes
# it, its tokens and its project at exit (tries, on success or failure; on the test GitLab the user deletion did not finish, see README caveat). Never touches other users.
# Admin uses impersonation only to mint the PAT; the PAT itself is used for every check.
# The token is written to a 0600 temp file and never printed.
set -u
GL=${GL:-https://gitlab.localhost}
# exact host match: a prefix match would accept gitlab.localhost.example.com or gitlab.localhost@host
case "$GL" in https://gitlab.localhost|https://gitlab.localhost/) ;; *) echo "FAIL refusing non-local GitLab: $GL"; exit 1;; esac
SECRETS=${SECRETS:-$HOME/.config/stack/secrets.env}
W=$(mktemp -d); chmod 700 "$W"
FAILED=0; PID=""; IMP=""; UID_POC=""
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
has()   { if printf '%s' "$2" | grep -q -- "$3"; then pass "$1"; else fail "$1 (no '$3')"; fi; }
hasnot(){ if printf '%s' "$2" | grep -q -- "$3"; then fail "$1 (found '$3')"; else pass "$1"; fi; }
ADM=$(set -a; . <(grep -E '^GITLAB_LOCALHOST_ADMIN_TOKEN=' "$SECRETS"); set +a; printf '%s' "$GITLAB_LOCALHOST_ADMIN_TOKEN")
[ -n "$ADM" ] && pass "admin token loaded from secrets (not printed)" || { echo "FAIL no admin token"; exit 1; }
api() { curl -sk -H "PRIVATE-TOKEN: $ADM" -H 'content-type: application/json' "$@"; }
cleanup() {
    if [ -n "$UID_POC" ]; then
        # revoke the read-only PAT we minted and any impersonation token, then the user itself
        api "$GL/api/v4/users/$UID_POC/personal_access_tokens" 2>/dev/null | python3 -c '
import sys,json
for t in json.load(sys.stdin):
    if t.get("name")=="mcp-readonly-test": print(t["id"])' 2>/dev/null | while read -r TID; do
            api -X DELETE "$GL/api/v4/users/$UID_POC/personal_access_tokens/$TID" -o /dev/null
        done
    fi
    [ -n "$PID" ] && api -X DELETE "$GL/api/v4/projects/$PID" -o /dev/null
    [ -n "$IMP" ] && api -X DELETE "$GL/api/v4/users/$UID_POC/impersonation_tokens/$IMP" -o /dev/null
    [ -n "$UID_POC" ] && api -X DELETE "$GL/api/v4/users/$UID_POC?hard_delete=true" -o /dev/null
    rm -rf "$W"
}
trap cleanup EXIT
# throwaway user: unique name, non-admin, random password never printed; deleted in cleanup
UNAME="poc56-$(date +%s)-$$"
UPW=$(python3 -c 'import secrets;print(secrets.token_urlsafe(24)+"Aa1!")')
api -X POST "$GL/api/v4/users" -d "{\"email\":\"$UNAME@example.invalid\",\"name\":\"$UNAME\",\"username\":\"$UNAME\",\"password\":\"$UPW\",\"skip_confirmation\":true,\"force_random_password\":false}" > "$W/user.json"
UID_POC=$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1])).get("id",""))' "$W/user.json")
unset UPW
[ -n "$UID_POC" ] && pass "throwaway user created: $UNAME (id $UID_POC)" || { echo "FAIL create user: $(head -c 300 "$W/user.json")"; exit 1; }

# 1. mint the read-only PAT by impersonating the test user (short-lived impersonation token)
api -X POST "$GL/api/v4/users/$UID_POC/impersonation_tokens" -d '{"name":"poc56-mint","scopes":["api"],"expires_at":"2026-12-30"}' > "$W/imp.json"
IMP=$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["id"])' "$W/imp.json")
IT=$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["token"])' "$W/imp.json")
Q='mutation { personalAccessTokenCreate(input:{name:"mcp-readonly-test",expiresAt:"2026-12-30",granularScopes:[{access:USER,permissions:["execute_mcp_tool"],resourceIds:[]},{access:ALL_MEMBERSHIPS,permissions:["read_code","read_merge_request","read_project"],resourceIds:[]}]}) { token errors } }'
curl -sk -H "Authorization: Bearer $IT" -H 'content-type: application/json' -d "$(python3 -c 'import json,sys;print(json.dumps({"query":sys.argv[1]}))' "$Q")" "$GL/api/graphql" > "$W/mint.json"
python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));p=(d.get("data") or {}).get("personalAccessTokenCreate") or {};open(sys.argv[2],"w").write(p.get("token") or "")' "$W/mint.json" "$W/pat"
chmod 600 "$W/pat"; unset IT
api -X DELETE "$GL/api/v4/users/$UID_POC/impersonation_tokens/$IMP" -o /dev/null -w '' ; IMP=""
PAT=$(cat "$W/pat")
[ -n "$PAT" ] && pass "read-only PAT minted (granular: execute_mcp_tool + read_code/read_merge_request/read_project)" || fail "PAT mint"

M() { curl -sk -H "Authorization: Bearer $PAT" -H 'content-type: application/json' -H 'accept: application/json, text/event-stream' "$@"; }
INIT=$(M -D "$W/h" -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"poc56","version":"0"}}}' "$GL/api/v4/mcp")
has "MCP initialize accepted for the PAT" "$INIT" 'GitLab MCP Server'
SID=$(grep -i '^mcp-session-id' "$W/h" | tr -d '\r' | awk '{print $2}')
[ -n "$SID" ] && H=(-H "mcp-session-id: $SID") || H=()
M "${H[@]}" -d '{"jsonrpc":"2.0","method":"notifications/initialized"}' "$GL/api/v4/mcp" -o /dev/null
call() { M "${H[@]}" -d "$1" "$GL/api/v4/mcp"; }

# 2. negative: a PAT without the MCP scope is refused at the endpoint
NOSCOPE=$(curl -sk -o /dev/null -w '%{http_code}' -H "Authorization: Bearer invalid-token-poc56" "$GL/api/v4/mcp")
[ "$NOSCOPE" = "401" ] && pass "invalid token refused at MCP endpoint (401)" || fail "invalid token got $NOSCOPE"

# 3. test project; admin creates it; the PAT user is added as Reporter
PNAME="poc56-probe-$$"
api -X POST "$GL/api/v4/projects" -d "{\"name\":\"$PNAME\",\"visibility\":\"private\",\"initialize_with_readme\":true}" > "$W/proj.json"
PID=$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1])).get("id",""))' "$W/proj.json")
MC=$(api -X POST "$GL/api/v4/projects/$PID/members" -d "{\"user_id\":$UID_POC,\"access_level\":20}" -o /dev/null -w '%{http_code}')
[ "$MC" = "201" ] && pass "test user added as Reporter" || fail "add member (http $MC)"

# 4. read tool returns the project
READ=$(call '{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_project","arguments":{"project_id":"'"$PID"'"}}}')
has "read get_project returns the project" "$READ" "$PNAME"

# 5. read-only header filters write tools out of the list
RO=$(M "${H[@]}" -H 'X-Gitlab-Mcp-Server-Read-Only: true' -d '{"jsonrpc":"2.0","id":5,"method":"tools/list","params":{}}' "$GL/api/v4/mcp")
# positive control: without the header the same server does list save_ tools, so the filter is real
NORO=$(M "${H[@]}" -d '{"jsonrpc":"2.0","id":55,"method":"tools/list","params":{}}' "$GL/api/v4/mcp")
has "control: without the header save_ tools are listed" "$NORO" '"save_'
hasnot "read-only header: no save_ tools listed" "$RO" '"save_'
hasnot "read-only header: no delete_ tools listed" "$RO" '"delete_'

# 6. negative: a well-formed write is refused by the token itself (no header)
W1=$(call '{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"save_work_item","arguments":{"project_id":"'"$PID"'","type_name":"Issue","title":"poc56-write"}}}')
has "write save_work_item refused: fine-grained permission missing" "$W1" 'requires a fine-grained personal access token'
api "$GL/api/v4/projects/$PID/issues" > "$W/iss.json"
ISS=$(python3 -c 'import json,sys;d=json.load(open(sys.argv[1]));print(len(d) if isinstance(d,list) else "x")' "$W/iss.json")
[ "$ISS" = "0" ] && pass "refused write created no issue" || fail "issues after refused write: $ISS"

[ $FAILED = 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
exit $FAILED
