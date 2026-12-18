#!/usr/bin/env bash
# PoC 16 (#133): Warden fronts local MCP and REST services with workload
# identity, per-call policy and audit. Uses its official dev playground only.
set -uo pipefail
WARDEN=${WARDEN:-warden}
read -r PORT AS_PORT BANK_PORT < <(python3 -c 'import socket
s = [socket.socket() for _ in range(3)]
for x in s: x.bind(("127.0.0.1", 0))
print(*(x.getsockname()[1] for x in s))
for x in s: x.close()')
ADDR=http://127.0.0.1:$PORT
SESSION=${WARDEN_SESSION_DIR:-}
OWN_SESSION=
W=$(mktemp -d)
FAILED=0
CONTAINER=
export WARDEN_ADDR=$ADDR

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got $2, want $3)"; fi; }
has() { if printf '%s' "$2" | grep -Eq -- "$3"; then pass "$1"; else fail "$1 (missing $3)"; fi; }
hasnot() { if printf '%s' "$2" | grep -Eq -- "$3"; then fail "$1 (found $3)"; else pass "$1"; fi; }
json() { python3 -c 'import json,sys; d=json.load(sys.stdin); print(d'"$1"')'; }
cleanup() {
    [ -z "$CONTAINER" ] || docker rm -f "$CONTAINER" >/dev/null 2>&1
    [ -z "$OWN_SESSION" ] || rm -rf "$OWN_SESSION"
    rm -rf "$W"
}
trap cleanup EXIT

command -v docker >/dev/null || { echo "FAIL start Warden: docker not found"; exit 1; }
IMAGE=ghcr.io/stephnangue/warden@sha256:4e0240e08271e190181f14b37d34151817604696c576182d67f1d208fa4e6d53
CONTAINER=zero-warden-poc-$$
docker run -d --rm --name "$CONTAINER" \
  -p "127.0.0.1:$PORT:$PORT" -p "127.0.0.1:$AS_PORT:$AS_PORT" -p "127.0.0.1:$BANK_PORT:$BANK_PORT" \
  "$IMAGE" server -dev-playground -dev-listen-address="0.0.0.0:$PORT" \
  -dev-playground-as-addr="0.0.0.0:$AS_PORT" \
  -dev-playground-bank-addr="127.0.0.1:$BANK_PORT" >/dev/null || exit 1
for _ in $(seq 1 60); do curl -fsS "$ADDR/v1/sys/health" >/dev/null 2>&1 && break; sleep 1; done
curl -fsS "$ADDR/v1/sys/health" | json "['initialized'], d['sealed'], d['version']" | grep -q 'True False' || exit 1
pass "Warden v0.23.0 playground is healthy"
if [ -z "$SESSION" ]; then SESSION=$W/session; OWN_SESSION=$SESSION; fi
export WARDEN_SESSION_DIR=$SESSION WARDEN_TOKEN= WARDEN_ROLE= WARDEN_NAMESPACE= WARDEN_CACERT=
"$WARDEN" login >/dev/null || exit 1
AGENT=$("$WARDEN" dev jwt agent agent-1 -ttl 1h 2>/dev/null)
ALICE=$("$WARDEN" dev jwt user alice -may-act agent-1 -ttl 1h 2>/dev/null)
OTHER=$("$WARDEN" dev jwt agent agent-2 -ttl 1h 2>/dev/null)
pass "short-lived workload JWTs mint without a root token"

mcp() { # mcp TOKEN PATH ID METHOD PARAMS [EXTRA_HEADER]
    local token=$1 path=$2 id=$3 method=$4 params=$5 extra=${6:-}
    local url=$ADDR$path sid session=()
    sid=$(curl -sS --max-time 10 -D- -o /dev/null \
        -H 'content-type: application/json' -H 'accept: application/json, text/event-stream' \
        -H "authorization: Bearer $token" ${extra:+-H "$extra"} \
        -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"poc","version":"0"}}}' \
        "$url" | sed -n 's/^mcp-session-id: //Ip' | tr -d '\r')
    if [ -n "$sid" ]; then
        session=(-H "mcp-session-id: $sid")
        curl -sS --max-time 10 -o /dev/null \
            -H 'content-type: application/json' -H 'accept: application/json, text/event-stream' \
            -H "authorization: Bearer $token" ${extra:+-H "$extra"} "${session[@]}" \
            -d '{"jsonrpc":"2.0","method":"notifications/initialized"}' "$url"
    fi
    curl -sS --max-time 10 \
        -H 'content-type: application/json' -H 'accept: application/json, text/event-stream' \
        -H "authorization: Bearer $token" ${extra:+-H "$extra"} "${session[@]}" \
        -d "{\"jsonrpc\":\"2.0\",\"id\":$id,\"method\":\"$method\",\"params\":$params}" "$url"
}
rest() { # rest TOKEN METHOD ROUTE [BODY]
    curl -sS --max-time 10 -w '\n%{http_code}' -X "$2" \
        -H "authorization: Bearer $1" -H 'content-type: application/json' \
        ${4:+--data "$4"} "$ADDR/v1/bank-api/role/teller/gateway/accounts/me$3"
}
BANK=/v1/bank/role/atm/gateway/
LIST=$(mcp "$AGENT" "$BANK" 2 tools/list '{}')
has "agent sees the allowed tool" "$LIST" '"name":"get_balance"'
hasnot "policy hides the privileged tool from discovery" "$LIST" '"name":"close_account"'
CALL=$(mcp "$AGENT" "$BANK" 3 tools/call '{"name":"close_account","arguments":{}}')
has "direct call to a hidden tool is refused" "$CALL" '"code":[[:space:]]*-32090'
has "allowed MCP call succeeds" "$(mcp "$AGENT" "$BANK" 4 tools/call '{"name":"withdraw","arguments":{"amount":50}}')" '"withdrawn":50'
has "MCP argument condition refuses an excessive withdrawal" "$(mcp "$AGENT" "$BANK" 5 tools/call '{"name":"withdraw","arguments":{"amount":300}}')" '"code":[[:space:]]*-32090'
cat >"$W/policy" <<'EOF'
path "bank/role/+/gateway*" {
  methods { allowed = ["tools/list", "tools/call"] }
  tools   { allowed = ["get_balance", "get_transactions", "withdraw", "deposit"] }
  condition = "call.tool != 'withdraw' || (has(call.args.amount) && call.args.amount <= 400)"
}
EOF
"$WARDEN" policy write -type mcp atm-tools "$W/policy" >/dev/null || exit 1
has "live policy update allows the new limit" "$(mcp "$AGENT" "$BANK" 6 tools/call '{"name":"withdraw","arguments":{"amount":300}}')" '"withdrawn":300'
check "missing identity gets HTTP 401" "$(curl -sS -o /dev/null -w '%{http_code}' -H 'content-type: application/json' -d '{}' "$ADDR$BANK")" 401
FORGED=$(printf '{"alg":"none"}' | basenc --base64url -w0 | tr -d =).$(printf '{"sub":"agent-1"}' | basenc --base64url -w0 | tr -d =).AAAA
check "forged identity gets HTTP 401" "$(curl -sS -o /dev/null -w '%{http_code}' -H "authorization: Bearer $FORGED" -H 'content-type: application/json' -d '{}' "$ADDR$BANK")" 401
pass "playground exposes two distinct workload identities"
[ "$AGENT" != "$OTHER" ] || fail "workload identities are not distinct"
has "second workload cannot act for the bound user" "$(mcp "$OTHER" /v1/bank-me/role/assistant/gateway/ 7 tools/list '{}' "X-Warden-Agent-Token: $OTHER")" '-32090'
has "bound workload and user can act together" "$(mcp "$ALICE" /v1/bank-me/role/assistant/gateway/ 8 tools/call '{"name":"get_balance","arguments":{}}' "X-Warden-Agent-Token: $AGENT")" '"account":"alice"'

OUT=$(rest "$AGENT" GET '')
check "REST request succeeds" "$(printf '%s' "$OUT" | tail -1)" 200
OUT=$(rest "$AGENT" POST /withdraw '{"amount":50}')
has "REST body policy allows a permitted withdrawal" "$OUT" '"withdrawn":50'
OUT=$(rest "$AGENT" POST /withdraw '{"amount":500}')
check "REST body policy refuses an excessive withdrawal" "$(printf '%s' "$OUT" | tail -1)" 403
AUDIT=$("$WARDEN" dev audit -decision deny -limit 50 -o json)
has "denials are audited with the workload and role" "$AUDIT" '"agent":[[:space:]]*"agent-1"'
has "audit records the denied role" "$AUDIT" '"role":[[:space:]]*"atm"'
hasnot "audit does not contain the workload JWT" "$AUDIT" "$AGENT"
pass "PoC uses only the local playground; no real service credentials"
exit "$FAILED"
