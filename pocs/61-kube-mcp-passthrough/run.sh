#!/usr/bin/env bash
# PoC 61 (#448): kubernetes-mcp-server v0.2.0 in passthrough mode, the bearer token of each MCP
# request is the Kubernetes token. Host part: server, RBAC, token mint, forged/expired/missing
# bearer, no fallback to a kubeconfig user or in-cluster config, Secret/write/unbound namespace
# refusals, burst latency. The sandbox part (relay, sandbox cannot reach 18093) runs in a VM, see README.md.
# Usage: ADMIN_KUBECONFIG=<file with CTX> [CTX=kind-stack] [PORT=18093] [KM=kubernetes-mcp-server] run.sh
# Needs: kubectl, a context with rights to create a namespace, RoleBindings and tokens; python3; curl.
set -u
CTX=${CTX:-kind-stack}
PORT=${PORT:-18093}
KM=${KM:-kubernetes-mcp-server}
NS=poc61-kube-mcp
NS_OTHER=poc61-other
K="kubectl --context $CTX"
W=$(mktemp -d); chmod 700 "$W"
FAILED=0; PID=
URL=http://127.0.0.1:$PORT/mcp
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got '$2', want '$3')"; fi; }
cleanup() {
    [ -n "$PID" ] && kill "$PID" 2>/dev/null
    $K delete namespace "$NS" "$NS_OTHER" --ignore-not-found --wait=false >/dev/null 2>&1
    rm -rf "$W"
}
trap cleanup EXIT

# --- cluster objects: one granted namespace (view via RoleBinding), one unbound namespace, a pod, a Secret
$K create namespace "$NS" >/dev/null && $K create namespace "$NS_OTHER" >/dev/null || { echo "FAIL setup"; exit 1; }
$K -n "$NS" create serviceaccount mcp-viewer >/dev/null
$K -n "$NS" create rolebinding mcp-viewer-view --clusterrole=view --serviceaccount="$NS:mcp-viewer" >/dev/null
$K -n "$NS" run probe-pod --image=registry.k8s.io/pause:3.9 --restart=Never >/dev/null 2>&1
$K -n "$NS" create secret generic poc61-secret --from-literal=k=POC61-SECRET-VALUE >/dev/null
$K -n "$NS_OTHER" run other-pod --image=registry.k8s.io/pause:3.9 --restart=Never >/dev/null 2>&1
SA="system:serviceaccount:$NS:mcp-viewer"

# --- the token the zero command prints: absolute kubectl path, no shell, no spaces
KUBECTL=$(command -v kubectl); KCFG=${ADMIN_KUBECONFIG:?set ADMIN_KUBECONFIG to a kubeconfig with the context}
TOKEN=$($KUBECTL --kubeconfig "$KCFG" --context "$CTX" -n "$NS" create token mcp-viewer --duration=10m) || { echo "FAIL mint"; exit 1; }
pass "mint: kubectl create token --duration=10m works"

# --- server kubeconfig: API URL and CA only, no user (passthrough)
SERVER=$($K config view --minify --raw -o jsonpath='{.clusters[0].cluster.server}')
CA=$($K config view --minify --raw -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')
cat > "$W/kubeconfig" <<KC
apiVersion: v1
kind: Config
clusters:
- name: stack
  cluster: {server: "$SERVER", certificate-authority-data: "$CA"}
contexts:
- name: stack
  context: {cluster: stack}
current-context: stack
KC
chmod 600 "$W/kubeconfig"
cat > "$W/config.toml" <<CFG
port = "$PORT"
bind_address = "127.0.0.1"
cluster_auth_mode = "passthrough"
require_oauth = true
skip_jwt_verification = true
read_only = true
disable_destructive = true
toolsets = ["core"]

[[denied_resources]]
group = ""
version = "v1"
kind = "Secret"
CFG

# No fallback: HOME is empty, no in-cluster env, KUBECONFIG is the API-only file.
env -i PATH="$PATH" HOME="$W/home" KUBECONFIG="$W/kubeconfig" "$KM" --config "$W/config.toml" >"$W/server.log" 2>&1 &
PID=$!
for _ in $(seq 1 50); do curl -s -o /dev/null "$URL" 2>/dev/null && break; sleep 0.2; done
LISTEN=$(ss -ltnH 2>/dev/null | awk '{print $4}' | grep -E ":$PORT\$" | sort -u)
check "listener on $PORT is exactly 127.0.0.1:$PORT" "$LISTEN" "127.0.0.1:$PORT"

HDR=(-H "content-type: application/json" -H "accept: application/json, text/event-stream")
# rpc BEARER SESSION ID METHOD PARAMS -> last data line or body
rpc() {
    local auth=() body
    [ -n "$1" ] && auth=(-H "Authorization: Bearer $1")
    body=$(curl -s -m 60 "${HDR[@]}" "${auth[@]}" ${2:+-H "mcp-session-id: $2"} -d "{\"jsonrpc\":\"2.0\",\"id\":$3,\"method\":\"$4\",\"params\":$5}" "$URL")
    printf '%s\n' "$body" | sed -n 's/^data: //p' | tail -1 | { read -r l && printf '%s' "$l"; } || printf '%s' "$body"
}
# session BEARER: initialize, print session id
session() {
    curl -s -D- -o /dev/null "${HDR[@]}" ${1:+-H "Authorization: Bearer $1"} -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"poc61","version":"0"}}}' "$URL" | sed -n 's/^[Mm]cp-[Ss]ession-[Ii]d: //p' | tr -d '\r'
}
# call BEARER SESSION NAME ARGS -> "ok|error" and text
call() {
    local r
    r=$(rpc "$1" "$2" $((RANDOM+10)) tools/call "{\"name\":\"$3\",\"arguments\":$4}")
    printf '%s' "$r" | python3 -c '
import sys,json
try: d=json.load(sys.stdin)
except Exception as e: print("parse-error|"+str(e)); raise SystemExit
res=d.get("result") or {}; err=d.get("error")
txt=" ".join(c.get("text","") for c in res.get("content",[]))
print(("error" if (res.get("isError") or err is not None) else "ok")+"|"+(txt or json.dumps(err or {})))'
}

# --- one MCP session, granted token: tools/list and reads
SID=$(session "$TOKEN")
[ -n "$SID" ] && pass "initialize with a valid bearer returns a session" || { fail "initialize with valid bearer"; exit 1; }
curl -s -o /dev/null -m 30 "${HDR[@]}" -H "Authorization: Bearer $TOKEN" -H "mcp-session-id: $SID" -d '{"jsonrpc":"2.0","method":"notifications/initialized"}' "$URL"
NAMES=$(printf '%s' "$(rpc "$TOKEN" "$SID" 2 tools/list '{}')" | python3 -c 'import sys,json; print(" ".join(sorted(t["name"] for t in json.load(sys.stdin)["result"]["tools"])))')
echo "tools: $NAMES"
R=$(call "$TOKEN" "$SID" pods_list_in_namespace "{\"namespace\":\"$NS\"}")
check "read: pods_list_in_namespace (granted namespace) returns the probe pod" "$(printf '%s' "$R" | grep -c probe-pod | sed 's/^[1-9][0-9]*$/yes/;s/^0$/no/')" "yes"
R=$(call "$TOKEN" "$SID" pods_get "{\"namespace\":\"$NS\",\"name\":\"probe-pod\"}")
check "read: pods_get returns ok" "${R%%|*}" "ok"
R=$(call "$TOKEN" "$SID" pods_list_in_namespace "{\"namespace\":\"$NS_OTHER\"}")
check "unbound namespace: pods_list_in_namespace refused by RBAC (no other-pod)" "$(printf '%s' "$R" | grep -c other-pod | sed 's/^[1-9][0-9]*$/yes/;s/^0$/no/')" "no"
R=$(call "$TOKEN" "$SID" resources_get "{\"apiVersion\":\"v1\",\"kind\":\"Secret\",\"namespace\":\"$NS\",\"name\":\"poc61-secret\"}")
check "Secret read: refused" "${R%%|*}" "error"
if printf '%s' "$R" | grep -q POC61-SECRET-VALUE; then fail "Secret value leaked"; else pass "Secret value not in any answer"; fi
R=$(call "$TOKEN" "$SID" pods_delete "{\"namespace\":\"$NS\",\"name\":\"probe-pod\"}")
check "write: pods_delete refused (not registered in read-only)" "${R%%|*}" "error"
R=$(call "$TOKEN" "$SID" resources_create_or_update "{\"resource\":\"{\\\"apiVersion\\\":\\\"v1\\\",\\\"kind\\\":\\\"ConfigMap\\\",\\\"metadata\\\":{\\\"name\\\":\\\"poc61-x\\\",\\\"namespace\\\":\\\"$NS\\\"}}\"}")
check "write: resources_create_or_update refused" "${R%%|*}" "error"
# RBAC-level checks (the same identity, kubectl): the server is not the only control
check "RBAC: SA cannot get secrets" "$($K auth can-i get secrets -n $NS --as=$SA)" "no"
check "RBAC: SA cannot create configmaps" "$($K auth can-i create configmaps -n $NS --as=$SA)" "no"
check "RBAC: SA cannot read pods in unbound namespace" "$($K auth can-i get pods -n $NS_OTHER --as=$SA)" "no"
check "not mutated: probe pod and Secret still there" "$($K -n $NS get pod probe-pod -o name 2>/dev/null)$($K -n $NS get secret poc61-secret -o name 2>/dev/null)" "pod/probe-pod
secret/poc61-secret"

# --- several calls, different tokens, one server: a second identity with no binding
$K -n "$NS" create serviceaccount mcp-nobind >/dev/null
TOKEN2=$($KUBECTL --kubeconfig "$KCFG" --context "$CTX" -n "$NS" create token mcp-nobind --duration=10m)
SID2=$(session "$TOKEN2")
R=$(call "$TOKEN2" "$SID2" pods_list_in_namespace "{\"namespace\":\"$NS\"}")
check "second token (no RoleBinding) is refused: no probe-pod" "$(printf '%s' "$R" | grep -c probe-pod | sed 's/^[1-9][0-9]*$/yes/;s/^0$/no/')" "no"
R=$(call "$TOKEN" "$SID" pods_get "{\"namespace\":\"$NS\",\"name\":\"probe-pod\"}")
check "first token still works in its own session after the second token" "${R%%|*}" "ok"

# --- bad bearers: missing, forged, wrong audience-less junk: no data
R=$(rpc "" "" 5 tools/call "{\"name\":\"pods_list_in_namespace\",\"arguments\":{\"namespace\":\"$NS\"}}")
check "no bearer: no data" "$(printf '%s' "$R" | grep -c probe-pod | sed 's/^[1-9][0-9]*$/yes/;s/^0$/no/')" "no"
FORGED=$(printf 'x%.0s' {1..40})
SIDF=$(session "$FORGED")
R=$(call "$FORGED" "$SIDF" pods_list_in_namespace "{\"namespace\":\"$NS\"}")
check "forged bearer: no data" "$(printf '%s' "$R" | grep -c probe-pod | sed 's/^[1-9][0-9]*$/yes/;s/^0$/no/')" "no"

# --- burst: 20 parallel calls with the granted token, all answered and correct
for i in $(seq 1 20); do ( call "$TOKEN" "$SID" pods_get "{\"namespace\":\"$NS\",\"name\":\"probe-pod\"}" > "$W/b$i" ) & done; wait
OK=$(cat "$W"/b* | grep -c '^ok|'); check "burst: 20 parallel pods_get all ok" "$OK" "20"

# --- latency: 10 sequential calls, median in ms
LAT=$(for i in $(seq 1 10); do /usr/bin/time -f %e curl -s -o /dev/null -m 60 "${HDR[@]}" -H "Authorization: Bearer $TOKEN" -H "mcp-session-id: $SID" -d "{\"jsonrpc\":\"2.0\",\"id\":$i,\"method\":\"tools/call\",\"params\":{\"name\":\"pods_get\",\"arguments\":{\"namespace\":\"$NS\",\"name\":\"probe-pod\"}}}" "$URL" 2>&1 >/dev/null | tail -1; done | sort -n | sed -n 5p)
echo "latency: median of 10 pods_get calls ~ ${LAT}s"

# --- removing the RoleBinding stops the next read
$K -n "$NS" delete rolebinding mcp-viewer-view >/dev/null
R=$(call "$TOKEN" "$SID" pods_get "{\"namespace\":\"$NS\",\"name\":\"probe-pod\"}")
check "after RoleBinding removal: next read refused" "${R%%|*}" "error"

echo "--- server log (tail; tokens are not logged)"
tail -5 "$W/server.log" | cut -c1-200
if grep -q "$TOKEN" "$W/server.log"; then fail "token found in server log"; else pass "no token in server log"; fi
[ "$FAILED" = 0 ] && echo "RESULT: PASS" || { echo "RESULT: FAIL"; exit 1; }
