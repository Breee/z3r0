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

exit $fail
