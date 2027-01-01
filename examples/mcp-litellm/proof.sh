#!/usr/bin/env bash
# Proof: the example key may call an allowed Grafana MCP tool and is refused for a
# tool it is not granted. Exits non-zero if either expectation fails.
# Expected behaviour is UNVERIFIED until run against a live proxy.
# Usage: LITELLM_URL=... KEY_FILE=... ./proof.sh
set -u
: "${LITELLM_URL:?set LITELLM_URL}"; : "${KEY_FILE:?set KEY_FILE}"
umask 077; tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
printf 'header = "Authorization: Bearer %s"\n' "$(cat "$KEY_FILE")" > "$tmp/auth"
# call <tool> -> writes body to $tmp/body, prints HTTP code
call() {
  curl -s -o "$tmp/body" -w '%{http_code}' -K "$tmp/auth" \
    -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
    -X POST "$LITELLM_URL/grafana/mcp" \
    -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"$1\",\"arguments\":{}}}"
}
fail=0

code=$(call list_datasources)
if [ "$code" = "200" ] && ! grep -q '"error"' "$tmp/body"; then
  echo "PASS allowed list_datasources: HTTP $code"
else
  echo "FAIL allowed list_datasources: HTTP $code (expected 200, no error)"; fail=1
fi

code=$(call update_dashboard)
if [ "$code" = "403" ] || { [ "$code" = "200" ] && grep -q '"error"' "$tmp/body"; }; then
  echo "PASS refused update_dashboard: HTTP $code"
else
  echo "FAIL refused update_dashboard: HTTP $code (expected 403 or JSON-RPC error)"; fail=1
fi

# Kubernetes MCP: allowed pods_list_in_namespace must succeed; Secret listing refused.
kcall() {
  curl -s -o "$tmp/kbody" -w '%{http_code}' -K "$tmp/auth" \
    -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
    -X POST "$LITELLM_URL/kubernetes/mcp" -d "$1"
}
code=$(kcall '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pods_list_in_namespace","arguments":{"namespace":"mcp-demo"}}}')
if [ "$code" = "200" ] && ! grep -q '"isError": *true' "$tmp/kbody"; then
  echo "PASS allowed kubernetes pods_list_in_namespace: HTTP $code"
else
  echo "FAIL allowed kubernetes pods_list_in_namespace: HTTP $code"; fail=1
fi
code=$(kcall '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"resources_list","arguments":{"apiVersion":"v1","kind":"Secret","namespace":"mcp-demo"}}}')
if [ "$code" = "403" ] || grep -q '"isError": *true' "$tmp/kbody" || grep -q '"error"' "$tmp/kbody"; then
  echo "PASS refused kubernetes Secret list: HTTP $code"
else
  echo "FAIL refused kubernetes Secret list: HTTP $code"; fail=1
fi

exit $fail
