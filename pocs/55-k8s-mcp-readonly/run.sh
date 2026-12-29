#!/usr/bin/env bash
# PoC 55 (ADR 0098 step 2, PoC A): kubernetes-mcp-server, read-only, on the kind-stack cluster.
# Identity: ServiceAccount bound to the built-in ClusterRole `view` (RoleBinding in one namespace),
# token from `kubectl create token --duration`. Server: read_only, disable_destructive,
# denied_resources Secret, bound to loopback.
# Prints PASS/FAIL per check (positive and negative). Cleans up its namespace, server and temp files.
# Usage: [CTX=kind-stack] [PORT=18193] run.sh
set -u
CTX=${CTX:-kind-stack}
NS=poc55-kube-mcp
PORT=${PORT:-18193}
KM=${KM:-kubernetes-mcp-server}
HERE=$(cd "$(dirname "$0")" && pwd)
W=$(mktemp -d)
chmod 700 "$W"
K="kubectl --context $CTX"
FAILED=0
PID=
URL=http://127.0.0.1:$PORT/mcp

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got '$2', want '$3')"; fi; }

cleanup() {
    [ -n "$PID" ] && kill "$PID" 2>/dev/null
    $K delete namespace "$NS" --ignore-not-found --wait=false >/dev/null 2>&1
    rm -rf "$W"
}
trap cleanup EXIT

# --- cluster objects: namespace, a pod to read, an identity bound to view, a Secret to be refused
$K create namespace "$NS" >/dev/null
$K -n "$NS" create serviceaccount mcp-reader >/dev/null
$K -n "$NS" create rolebinding mcp-reader-view --clusterrole=view --serviceaccount="$NS:mcp-reader" >/dev/null
$K -n "$NS" run probe-pod --image=registry.k8s.io/pause:3.9 --restart=Never >/dev/null 2>&1
$K -n "$NS" create secret generic poc55-secret --from-literal=k=POC55-SECRET-VALUE >/dev/null

# --- negative identity checks with kubectl (RBAC, not the MCP server)
SA="system:serviceaccount:$NS:mcp-reader"
check "RBAC: SA can get pods in its namespace" "$($K auth can-i get pods -n $NS --as=$SA)" "yes"
check "RBAC: SA cannot get secrets (view has no Secret rule)" "$($K auth can-i get secrets -n $NS --as=$SA)" "no"
check "RBAC: SA cannot delete pods" "$($K auth can-i delete pods -n $NS --as=$SA)" "no"
check "RBAC: SA cannot read pods in kube-system" "$($K auth can-i get pods -n kube-system --as=$SA)" "no"

# --- token: short-lived, written to a 600 file, never printed
TOKEN=$($K -n "$NS" create token mcp-reader --duration=20m) || { echo "FAIL token"; exit 1; }
CA=$($K config view --minify --raw --context "$CTX" -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')
SERVER=$($K config view --minify --raw --context "$CTX" -o jsonpath='{.clusters[0].cluster.server}')
cat > "$W/kubeconfig" <<EOF
apiVersion: v1
kind: Config
clusters:
- name: stack
  cluster: {server: "$SERVER", certificate-authority-data: "$CA"}
contexts:
- name: mcp
  context: {cluster: stack, user: mcp-reader, namespace: $NS}
current-context: mcp
users:
- name: mcp-reader
  user: {token: "$TOKEN"}
EOF
chmod 600 "$W/kubeconfig"
unset TOKEN CA
cat > "$W/config.toml" <<EOF
port = "$PORT"
bind_address = "127.0.0.1"
read_only = true
disable_destructive = true
toolsets = ["core"]

[[denied_resources]]
group = ""
version = "v1"
kind = "Secret"
EOF

# --- start the server, loopback only
KUBECONFIG="$W/kubeconfig" "$KM" --config "$W/config.toml" >"$W/server.log" 2>&1 &
PID=$!
for _ in $(seq 1 50); do
    curl -s -o /dev/null "$URL" 2>/dev/null && break
    sleep 0.2
done
# the listening address must be loopback only
if ss -ltn 2>/dev/null | grep -q "127.0.0.1:$PORT"; then pass "server listens on 127.0.0.1:$PORT"; else fail "server not on loopback"; fi
if ss -ltn 2>/dev/null | grep -qE "(0\.0\.0\.0|\[::\]|\*):$PORT\b"; then fail "server bound to a non-loopback address"; else pass "server not on any other address"; fi

# --- MCP client: initialize, then one call; prints the JSON-RPC response (SSE data line if any)
HDR=(-H "content-type: application/json" -H "accept: application/json, text/event-stream")
rpc() { # rpc SESSION ID METHOD PARAMS
    local body
    body=$(curl -s -m 60 "${HDR[@]}" ${1:+-H "mcp-session-id: $1"} -d "{\"jsonrpc\":\"2.0\",\"id\":$2,\"method\":\"$3\",\"params\":$4}" "$URL")
    printf '%s\n' "$body" | sed -n 's/^data: //p' | tail -1 | { read -r l && printf '%s' "$l"; } || printf '%s' "$body"
}
SID=$(curl -s -D- -o /dev/null "${HDR[@]}" -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"poc55","version":"0"}}}' "$URL" | sed -n 's/^[Mm]cp-[Ss]ession-[Ii]d: //p' | tr -d '\r')
if [ -n "$SID" ]; then pass "MCP initialize returns a session"; else fail "MCP initialize (no session id)"; echo "--- server log"; tail -20 "$W/server.log"; exit 1; fi
curl -s -o /dev/null -m 30 "${HDR[@]}" -H "mcp-session-id: $SID" -d '{"jsonrpc":"2.0","method":"notifications/initialized"}' "$URL"

TOOLS=$(rpc "$SID" 2 tools/list '{}')
NAMES=$(printf '%s' "$TOOLS" | python3 -c 'import sys,json; d=json.load(sys.stdin); print(" ".join(sorted(t["name"] for t in d["result"]["tools"])))' 2>/dev/null)
echo "tools: $NAMES"
hastool() { case " $NAMES " in *" $1 "*) return 0;; esac; return 1; }
for t in pods_delete resources_create_or_update resources_delete pods_exec pods_run pods_patch; do
    if hastool "$t"; then fail "write tool listed: $t"; else pass "write tool not listed: $t"; fi
done
if hastool pods_list_in_namespace; then pass "read tool listed: pods_list_in_namespace"; else fail "read tool missing: pods_list_in_namespace"; fi

call() { # call NAME ARGS_JSON -> prints "isError|text"
    local r
    r=$(rpc "$SID" $((RANDOM+10)) tools/call "{\"name\":\"$1\",\"arguments\":$2}")
    printf '%s' "$r" | python3 -c '
import sys,json
try:
    d=json.load(sys.stdin)
except Exception as e:
    print("parse-error|"+str(e)); raise SystemExit
res=d.get("result") or {}
err=d.get("error")
txt=" ".join(c.get("text","") for c in res.get("content",[]))
iserr = bool(res.get("isError")) or err is not None
print(("error" if iserr else "ok")+"|"+(txt if txt else json.dumps(err or {}))[:400])'
}

# positive: a pod read works
R=$(call pods_list_in_namespace "{\"namespace\":\"$NS\"}")
check "read: pods_list_in_namespace returns the probe pod" "$(printf '%s' "$R" | grep -c probe-pod | sed 's/^[1-9][0-9]*$/yes/;s/^0$/no/')" "yes"
check "read: pods_list_in_namespace is not an error" "${R%%|*}" "ok"

# negative: a Secret read is refused (denied_resources and view both)
R=$(call resources_get "{\"apiVersion\":\"v1\",\"kind\":\"Secret\",\"namespace\":\"$NS\",\"name\":\"poc55-secret\"}")
check "refused: resources_get Secret is an error" "${R%%|*}" "error"
if printf '%s' "$R" | grep -q 'POC55-SECRET-VALUE'; then fail "Secret value leaked"; else pass "refused: Secret value not in the answer"; fi
if printf '%s' "$R" | grep -q 'not allowed'; then pass "refused: server says resource not allowed"; else fail "refusal text missing ('not allowed')"; fi

# negative: a write is refused (write tool not listed; direct call also refused)
R=$(call pods_delete "{\"namespace\":\"$NS\",\"name\":\"probe-pod\"}")
check "refused: pods_delete call is an error" "${R%%|*}" "error"
R=$(call resources_create_or_update "{\"resource\":\"{\\\"apiVersion\\\":\\\"v1\\\",\\\"kind\\\":\\\"ConfigMap\\\",\\\"metadata\\\":{\\\"name\\\":\\\"poc55-x\\\",\\\"namespace\\\":\\\"$NS\\\"}}\"}")
check "refused: resources_create_or_update call is an error" "${R%%|*}" "error"

# the cluster itself is unchanged by the refused calls
check "cluster: probe pod still there" "$($K -n $NS get pod probe-pod -o name 2>/dev/null)" "pod/probe-pod"
check "cluster: Secret still there" "$($K -n $NS get secret poc55-secret -o name 2>/dev/null)" "secret/poc55-secret"
check "cluster: no ConfigMap created" "$($K -n $NS get configmap poc55-x -o name 2>/dev/null)" ""

echo "--- server log (last lines, no tokens)"
tail -5 "$W/server.log" | sed 's/eyJ[A-Za-z0-9._-]*/<redacted>/g'
if [ $FAILED = 0 ]; then echo "RESULT: PASS"; else echo "RESULT: FAIL"; fi
exit $FAILED
