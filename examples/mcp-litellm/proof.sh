#!/usr/bin/env bash
# Proof: the example key may call an allowed MCP tool and is refused for a non-allowed one.
# Usage: LITELLM_URL=... KEY_FILE=... ./proof.sh
set -u
: "${LITELLM_URL:?}"; : "${KEY_FILE:?}"
umask 077; tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
printf 'header = "Authorization: Bearer %s"\n' "$(cat "$KEY_FILE")" > "$tmp/auth"
call() { curl -s -o /dev/null -w '%{http_code}' -K "$tmp/auth" -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' -X POST "$LITELLM_URL/grafana/mcp" \
  -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"tools/call\",\"params\":{\"name\":\"$1\",\"arguments\":{}}}"; }
echo "allowed  (list_datasources):  HTTP $(call list_datasources)"
echo "refused  (update_dashboard):  HTTP $(call update_dashboard)"
