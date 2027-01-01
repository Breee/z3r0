#!/usr/bin/env bash
# Proof: the example key may call allowed MCP tools and is refused for the rest.
# Checks each response's JSON-RPC result (LiteLLM answers refusals as isError,
# not HTTP 403). Exits non-zero if any expectation fails.
# Usage: LITELLM_URL=... KEY_FILE=... ./proof.sh
set -u
: "${LITELLM_URL:?set LITELLM_URL}"; : "${KEY_FILE:?set KEY_FILE}"
umask 077; tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
printf 'header = "Authorization: Bearer %s"\n' "$(cat "$KEY_FILE")" > "$tmp/auth"
fail=0

# tool_call <server> <tool> <json-args> -> prints "ok" | "refused" | "error:<code>"
tool_call() {
  local body code
  body=$(printf '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"%s","arguments":%s}}' "$2" "$3")
  code=$(curl -s -o "$tmp/resp" -w '%{http_code}' -K "$tmp/auth" \
    -H 'Content-Type: application/json' -H 'Accept: application/json, text/event-stream' \
    -X POST "$LITELLM_URL/$1/mcp" -d "$body")
  if [ "$code" != "200" ]; then echo "error:$code"; return; fi
  # SSE framing: take the data: line; parse isError from the JSON.
  python3 - "$tmp/resp" <<'PY'
import json,sys
lines=[l[5:].strip() for l in open(sys.argv[1]) if l.startswith("data:")]
r=json.loads(lines[-1]) if lines else {}
res=r.get("result",{})
if "error" in r: print("refused")
elif res.get("isError"): print("refused")
else: print("ok")
PY
}

expect() { # expect <label> <want ok|refused> <got>
  if [ "$3" = "$2" ]; then echo "PASS $1: $3"; else echo "FAIL $1: got $3, want $2"; fail=1; fi
}

expect "grafana allowed list_datasources"  ok      "$(tool_call grafana list_datasources '{}')"
expect "grafana refused update_dashboard"  refused "$(tool_call grafana update_dashboard '{"dashboard":{"title":"x"}}')"
expect "kubernetes allowed pods_list_in_namespace" ok "$(tool_call kubernetes pods_list_in_namespace '{"namespace":"mcp-demo"}')"
expect "kubernetes refused Secret list"    refused "$(tool_call kubernetes resources_list '{"apiVersion":"v1","kind":"Secret","namespace":"mcp-demo"}')"

exit $fail
