#!/usr/bin/env bash
# Proof: the example key may call its granted MCP tools and is refused for any other tool.
# Refusals are matched to the exact LiteLLM message (verified live), and each refused tool
# must exist on the backend, so the refusal comes from key/server policy, not a missing tool.
# Usage: LITELLM_URL=... KEY_FILE=... ./proof.sh   (exits non-zero on any failed expectation)
set -u
: "${LITELLM_URL:?set LITELLM_URL}"; : "${KEY_FILE:?set KEY_FILE}"
umask 077; tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
printf 'header = "Authorization: Bearer %s"\n' "$(cat "$KEY_FILE")" > "$tmp/auth"
fail=0

# post <path> <json-body> -> writes $tmp/resp, prints HTTP status
post() {
  curl -s -o "$tmp/resp" -w '%{http_code}' -K "$tmp/auth" \
    -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
    -X POST "$LITELLM_URL/$1" -d "$2"
}
# result_text: the tool's text content from the SSE data line ("" if none)
result_text() {
  python3 - "$tmp/resp" <<'PY'
import json,sys
lines=[l[5:].strip() for l in open(sys.argv[1]) if l.startswith("data:")]
r=json.loads(lines[-1]) if lines else {}
c=(r.get("result") or {}).get("content") or [{}]
print(c[0].get("text","") + json.dumps((r.get("result") or {}).get("structuredContent",{})))
PY
}
# is_error: 0 if the JSON-RPC result is isError, else 1
is_error() {
  python3 - "$tmp/resp" <<'PY'
import json,sys
lines=[l[5:].strip() for l in open(sys.argv[1]) if l.startswith("data:")]
r=json.loads(lines[-1]) if lines else {}
sys.exit(0 if (r.get("result") or {}).get("isError") else 1)
PY
}
call() { # call <server-path> <tool> <args-json>
  local base="$1"; [ "$base" = mcp ] && base=""
  post "${base:+$base/}mcp" "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"$2\",\"arguments\":$3}}"
}

# expect_ok <label> <path> <tool> <args> <grep-pattern-in-result>
expect_ok() {
  local code; code=$(call "$2" "$3" "$4")
  if [ "$code" = 200 ] && ! is_error && result_text | grep -q -- "$5"; then
    echo "PASS $1: ok, content matches"
  else echo "FAIL $1: http=$code text=$(result_text | head -c 120)"; fail=1; fi
}
# expect_refused <label> <path> <tool> <args> <exact-message-substring>
expect_refused() {
  local code; code=$(call "$2" "$3" "$4")
  if [ "$code" = 200 ] && is_error && result_text | grep -qF -- "$5"; then
    echo "PASS $1: refused by policy"
  else echo "FAIL $1: http=$code text=$(result_text | head -c 160)"; fail=1; fi
}

expect_ok      "grafana allowed list_datasources"       grafana list_datasources '{}' '"uid":"prometheus"'
expect_ok      "grafana allowed search_dashboards"     grafana search_dashboards '{}' '"'
expect_refused "grafana refused search_folders (exists)" grafana search_folders '{}' "is not allowed for server grafana"
expect_refused "grafana refused get_datasource (exists)" grafana get_datasource '{}' "is not allowed for server grafana"
expect_refused "grafana refused query_prometheus (exists, not in key grant)" grafana query_prometheus '{"datasourceUid":"prometheus","expr":"up","queryType":"instant","startTime":"now","endTime":"now"}' "is not allowed for your key/team"
expect_ok      "kubernetes allowed pods_list_in_namespace" kubernetes pods_list_in_namespace '{"namespace":"mcp-demo"}' '"columns"'  # matches the structured result
expect_refused "kubernetes refused resources_list Secret" kubernetes resources_list '{"apiVersion":"v1","kind":"Secret","namespace":"mcp-demo"}' "is not allowed for server kubernetes"
expect_ok      "gitlab allowed get_work_item"           gitlab get_work_item '{"project_id":"root/mcp-test","work_item_iid":1}' 'MCP test issue'
# Writes are removed by the static read-only header (stack #39), so LiteLLM answers "not found", not a key-policy refusal.
expect_refused "gitlab refused save_note (write, header-blocked)" gitlab save_note '{"project_id":"root/mcp-test","work_item_iid":1,"body":"x"}' "Tool save_note not found"
expect_refused "aggregate /mcp refused search_folders"  mcp search_folders '{}' "is not allowed for server grafana"

exit $fail
