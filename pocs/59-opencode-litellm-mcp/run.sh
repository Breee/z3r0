#!/usr/bin/env bash
# PoC 59: opencode lists and calls an MCP tool through LiteLLM v1.115.0 with a restricted,
# non-admin user's key. Direct path only (opencode -> LiteLLM /mcp). Not tested: the OpenShell
# placeholder/egress path and zero's relay (see README). Own throwaway stack on loopback:
# a Python MCP stub, Postgres and LiteLLM in docker compose. Own XDG home. Cleans up after itself.
# Usage: run.sh   (needs docker compose, python3, opencode, curl)
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
W=$(mktemp -d /dev/shm/poc59.XXXXXX); chmod 700 "$W"
MCP=18259; PROXY=14059; DBP=15459
P=http://127.0.0.1:$PROXY; MASTER=sk-poc59-master
FAILED=0; STUB=
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got '$2', want '$3')"; fi; }
cleanup() {
    [ -f "$W/compose.yaml" ] && (cd "$W" && docker compose -f compose.yaml down -v >/dev/null 2>&1)
    [ -n "$STUB" ] && kill "$STUB" 2>/dev/null
    rm -rf "$W"
}
trap cleanup EXIT
if ss -ltn 2>/dev/null | grep -qE ":($MCP|$PROXY|$DBP)\b"; then echo "FAIL port in use"; exit 1; fi

# 1. MCP stub: two tools, streamable HTTP
python3 "$HERE/mcpstub.py" 2>"$W/stub.log" & STUB=$!
for _ in $(seq 1 50); do curl -s -o /dev/null "http://127.0.0.1:$MCP/" && break; sleep 0.2; done

# 2. LiteLLM v1.115.0 + Postgres; the stub is allow_all_keys: false
cat > "$W/config.yaml" <<YAML
general_settings:
  master_key: os.environ/LITELLM_MASTER_KEY
  store_model_in_db: true
litellm_settings:
  telemetry: false
mcp_servers:
  poc:
    server_id: poc-stub
    url: "http://127.0.0.1:$MCP"
    transport: "http"
    description: "PoC 59 stub"
    allow_all_keys: false
YAML
cat > "$W/compose.yaml" <<YAML
name: poc59-litellm
services:
  db:
    image: postgres:16-alpine
    environment: {POSTGRES_USER: poc, POSTGRES_PASSWORD: poc59-db, POSTGRES_DB: litellm}
    ports: ["127.0.0.1:$DBP:5432"]
    healthcheck: {test: ["CMD-SHELL","pg_isready -U poc -d litellm"], interval: 2s, retries: 30}
  proxy:
    image: ghcr.io/berriai/litellm:v1.115.0
    command: ["--host","127.0.0.1","--port","$PROXY","--config","/app/config/config.yaml"]
    environment:
      DATABASE_URL: postgresql://poc:poc59-db@127.0.0.1:$DBP/litellm
      LITELLM_MASTER_KEY: $MASTER
      STORE_MODEL_IN_DB: "True"
    volumes: ["$W/config.yaml:/app/config/config.yaml:ro"]
    network_mode: host
YAML
(cd "$W" && docker compose -f compose.yaml up -d >/dev/null 2>&1)
for _ in $(seq 1 120); do curl -s -o /dev/null "$P/health/liveliness" && break; sleep 1; done
check "proxy answers liveliness" "$(curl -s -o /dev/null -w '%{http_code}' $P/health/liveliness)" "200"

# 3. non-admin user (no team, no enterprise features); the user mints the key itself
M=(-H "Authorization: Bearer $MASTER" -H 'content-type: application/json')
curl -s "${M[@]}" "$P/user/new" -d '{"user_id":"poc59-user","user_role":"internal_user"}' >/dev/null
U=$(curl -s "${M[@]}" "$P/key/generate" -d '{"user_id":"poc59-user","key_alias":"poc59-user"}' | python3 -c 'import sys,json;print(json.load(sys.stdin).get("key",""))')
check "non-admin user key minted" "$([ -n "$U" ] && echo yes)" "yes"

# 4. the restriction is refused for a non-allow_all_keys server (expected in 1.115.0)
REF=$(curl -s -H "Authorization: Bearer $U" -H 'content-type: application/json' "$P/key/generate" \
  -d '{"key_alias":"poc59-refused","object_permission":{"mcp_servers":["poc-stub"]}}')
has() { printf '%s' "$2" | grep -q -- "$3" && pass "$1" || fail "$1"; }
has "non-admin cannot grant a non-allow_all_keys server (403, not in a team)" "$REF" "Only globally available"

# 5. the proxy flips the stub to allow_all_keys: true (config change, restart) so the non-admin key can be restricted
sed -i 's/allow_all_keys: false/allow_all_keys: true/' "$W/config.yaml"
(cd "$W" && docker compose -f compose.yaml restart proxy >/dev/null 2>&1)
for _ in $(seq 1 120); do curl -s -o /dev/null "$P/health/liveliness" && break; sleep 1; done
R=$(curl -s -H "Authorization: Bearer $U" -H 'content-type: application/json' "$P/key/generate" \
  -d '{"key_alias":"poc59-restricted","object_permission":{"mcp_servers":["poc-stub"],"mcp_tool_permissions":{"poc-stub":["poc_read"]}}}' \
  | python3 -c 'import sys,json;print(json.load(sys.stdin).get("key",""))')
check "non-admin key restricted to poc_read minted" "$([ -n "$R" ] && echo yes)" "yes"

# 6. REST and /mcp views, and the proxy's refusal of poc_secret
J='content-type: application/json'
TL=$(curl -s -H "Authorization: Bearer $R" "$P/mcp-rest/tools/list")
has "mcp-rest tools/list shows poc_read" "$TL" '"poc_read"'
SEC=$(curl -s -H "Authorization: Bearer $R" -H "$J" -X POST "$P/mcp-rest/tools/call" -d '{"server_id":"poc-stub","name":"poc_secret","arguments":{}}')
has "restricted key refused poc_secret by the proxy" "$SEC" "is not allowed for your key"
if printf '%s' "$SEC" | grep -q POC59-SECRET-VALUE; then fail "poc_secret value leaked"; else pass "poc_secret value not in the answer"; fi

# 7. opencode (real client) with the restricted key as a remote MCP server, own XDG home
mkdir -p "$W/xdg/config/opencode" "$W/xdg/data" "$W/xdg/state" "$W/proj"
cat > "$W/xdg/config/opencode/opencode.json" <<JSON
{"\$schema":"https://opencode.ai/config.json",
 "mcp":{"litellm":{"type":"remote","url":"$P/mcp","headers":{"Authorization":"Bearer $R"},"enabled":true}}}
JSON
cd "$W/proj" && XDG_CONFIG_HOME="$W/xdg/config" XDG_DATA_HOME="$W/xdg/data" XDG_STATE_HOME="$W/xdg/state" \
  timeout 300 opencode run --standalone --print-logs --log-level debug \
  "Call the tool whose name ends in poc_read exactly once and reply with its output verbatim." > "$W/run.txt" 2>&1
has "opencode connected to LiteLLM MCP server litellm" "$(cat "$W/run.txt")" 'mcp connected" server=litellm'
has "opencode output contains the poc_read result" "$(grep -v timestamp= "$W/run.txt")" 'POC59-READ-OK'
has "stub received tools/call poc_read" "$(cat "$W/stub.log")" '^CALL poc_read$'
if grep -q '^CALL poc_secret$' "$W/stub.log"; then fail "stub received tools/call poc_secret"; else pass "stub never received tools/call poc_secret"; fi
[ $FAILED = 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
exit $FAILED
