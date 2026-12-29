#!/usr/bin/env bash
# PoC 57 (ADR 0098 step 4, PoC C): LiteLLM v1.115.0 with a per-key MCP server list.
# The kube MCP server from PoC 55 (kubernetes-mcp-server, read-only, view RBAC) sits behind the proxy.
# allow_all_keys: false on the server. Keys carry object_permission.mcp_servers / mcp_tool_permissions.
# Own throwaway proxy + Postgres on loopback (never the team LiteLLM). Cleans up everything it made.
# Usage: run.sh   (needs docker compose, kubectl context kind-stack, kubernetes-mcp-server)
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
HERE=$(cd "$(dirname "$0")" && pwd)
CTX=${CTX:-kind-stack}
NS=poc57-litellm
KPORT=${KPORT:-18193}
PPORT=${PPORT:-14000}
KM=${KM:-kubernetes-mcp-server}
MASTER=sk-poc57-master
PROXY=http://127.0.0.1:$PPORT
W=$(mktemp -d); chmod 700 "$W"
K="kubectl --context $CTX"
if $K get ns "$NS" >/dev/null 2>&1; then echo "FAIL namespace $NS exists (left by an earlier run)"; exit 1; fi
FAILED=0
KPID=
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got '$2', want '$3')"; fi; }
has()   { if printf '%s' "$2" | grep -q -- "$3"; then pass "$1"; else fail "$1 (no '$3')"; fi; }
hasnot(){ if printf '%s' "$2" | grep -q -- "$3"; then fail "$1 (found '$3')"; else pass "$1"; fi; }

cleanup() {
    [ -f "$W/compose.yaml" ] && (cd "$W" && docker compose -f compose.yaml down -v >/dev/null 2>&1)
    [ -n "$KPID" ] && kill "$KPID" 2>/dev/null
    $K delete namespace "$NS" --ignore-not-found --wait=false >/dev/null 2>&1
    rm -rf "$W"
}
trap cleanup EXIT

# --- 1. kube server (PoC 55 identity: SA bound to view, read_only, Secret denied, loopback)
$K create namespace "$NS" >/dev/null
$K -n "$NS" create serviceaccount mcp-reader >/dev/null
$K -n "$NS" create rolebinding mcp-reader-view --clusterrole=view --serviceaccount="$NS:mcp-reader" >/dev/null
$K -n "$NS" run probe-pod --image=registry.k8s.io/pause:3.9 --restart=Never >/dev/null 2>&1
$K -n "$NS" create secret generic poc57-secret --from-literal=k=POC57-SECRET-VALUE >/dev/null
T=$($K -n "$NS" create token mcp-reader --duration=30m)
CA=$($K config view --minify --raw --context "$CTX" -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')
S=$($K config view --minify --raw --context "$CTX" -o jsonpath='{.clusters[0].cluster.server}')
printf 'apiVersion: v1\nkind: Config\nclusters:\n- name: s\n  cluster: {server: "%s", certificate-authority-data: "%s"}\ncontexts:\n- name: c\n  context: {cluster: s, user: u, namespace: %s}\ncurrent-context: c\nusers:\n- name: u\n  user: {token: "%s"}\n' "$S" "$CA" "$NS" "$T" > "$W/kc"
chmod 600 "$W/kc"; unset T CA
printf 'port = "%s"\nbind_address = "127.0.0.1"\nread_only = true\ndisable_destructive = true\ntoolsets = ["core"]\n[[denied_resources]]\ngroup = ""\nversion = "v1"\nkind = "Secret"\n' "$KPORT" > "$W/km.toml"
KUBECONFIG="$W/kc" "$KM" --config "$W/km.toml" >"$W/km.log" 2>&1 &
KPID=$!
for _ in $(seq 1 50); do curl -s -o /dev/null "http://127.0.0.1:$KPORT/mcp" && break; sleep 0.2; done

# --- 2. LiteLLM v1.115.0, own Postgres, host networking so it reaches the loopback kube server
cat > "$W/config.yaml" <<EOF
general_settings:
  master_key: os.environ/LITELLM_MASTER_KEY
  store_model_in_db: true
litellm_settings:
  telemetry: false
mcp_servers:
  kube:
    server_id: kube-ro
    url: "http://127.0.0.1:$KPORT/mcp"
    transport: "http"
    description: "kubernetes-mcp-server read-only (PoC 55)"
    allow_all_keys: false
EOF
cat > "$W/compose.yaml" <<EOF
name: poc57-litellm
services:
  db:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: poc
      POSTGRES_PASSWORD: poc57-db
      POSTGRES_DB: litellm
    ports: ["127.0.0.1:15432:5432"]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U poc -d litellm"]
      interval: 2s
      retries: 30
  proxy:
    image: ghcr.io/berriai/litellm:v1.115.0
    command: ["--host", "127.0.0.1", "--port", "$PPORT", "--config", "/app/config/config.yaml"]
    environment:
      DATABASE_URL: postgresql://poc:poc57-db@127.0.0.1:15432/litellm
      LITELLM_MASTER_KEY: $MASTER
      STORE_MODEL_IN_DB: "True"
    volumes: ["$W/config.yaml:/app/config/config.yaml:ro"]
    network_mode: host
EOF
# start clean: refuse to run over a stack left by an earlier run
if ss -ltn 2>/dev/null | grep -qE ":($PPORT|15432)\b"; then echo "FAIL port $PPORT or 15432 already in use"; exit 1; fi
(cd "$W" && docker compose -f compose.yaml up -d >/dev/null 2>&1)
for _ in $(seq 1 120); do curl -s -o /dev/null "$PROXY/health/liveliness" && break; sleep 1; done
check "proxy answers liveliness" "$(curl -s -o /dev/null -w '%{http_code}' $PROXY/health/liveliness)" "200"

A=(-s -H "Authorization: Bearer $MASTER" -H 'content-type: application/json')
mk() { curl "${A[@]}" -X POST "$PROXY/key/generate" -d "$1" | python3 -c 'import sys,json;d=json.load(sys.stdin);print(d.get("key",""))'; }
KG=$(mk '{"key_alias":"poc57-granted","object_permission":{"mcp_servers":["kube"]}}')
KT=$(mk '{"key_alias":"poc57-tool","object_permission":{"mcp_servers":["kube"],"mcp_tool_permissions":{"kube":["pods_list_in_namespace"]}}}')
KR=$(mk '{"key_alias":"poc57-refused","object_permission":{"mcp_servers":["no-mcp-servers"]}}')
KN=$(mk '{"key_alias":"poc57-nogrant"}')
[ -n "$KG$KT$KR$KN" ] && pass "created 4 keys" || fail "key creation"
# the grant is stored: read it back from the key list (key/info does not echo it in 1.115)
STORED=$(curl "${A[@]}" "$PROXY/key/list?return_full_object=true" | python3 -c '
import sys,json
d=json.load(sys.stdin); ks=d.get("keys",d)
g={k["key_alias"]:(k.get("object_permission") or {}) for k in ks if str(k.get("key_alias","")).startswith("poc57-")}
print(json.dumps({a:g[a].get("mcp_servers") for a in g}, sort_keys=True))')
has "stored: granted key holds mcp_servers [kube]" "$STORED" '"poc57-granted": \["kube"\]'
# no grant is stored as null or []; both mean "no server". The behaviour is checked below.
if printf '%s' "$STORED" | python3 -c 'import sys,json;d=json.load(sys.stdin);sys.exit(0 if not d.get("poc57-nogrant") else 1)'; then pass "stored: no-grant key holds no servers"; else fail "stored: no-grant key holds servers"; fi

# --- 3. the checks: what each key can do through the proxy
rest() { curl -s -H "Authorization: Bearer $1" -H 'content-type: application/json' "$@" 2>/dev/null; }
LIST=$(curl -s -H "Authorization: Bearer $KG" "$PROXY/mcp-rest/tools/list")
has "granted key lists kube tools" "$LIST" '"pods_list_in_namespace"'
LIST_T=$(curl -s -H "Authorization: Bearer $KT" "$PROXY/mcp-rest/tools/list")
check "tool-limited key lists exactly one tool" "$(printf '%s' "$LIST_T" | python3 -c 'import sys,json;print(len(json.load(sys.stdin).get("tools",[])))')" "1"
hasnot "tool-limited key does not list resources_get" "$LIST_T" '"resources_get"'
LIST_N=$(curl -s -H "Authorization: Bearer $KN" "$PROXY/mcp-rest/tools/list")
check "no-grant key lists no tools" "$(printf '%s' "$LIST_N" | python3 -c 'import sys,json;print(len(json.load(sys.stdin).get("tools",[])))')" "0"
has "no-grant key refused: access_denied" "$LIST_N" 'access_denied'
LIST_R=$(curl -s -H "Authorization: Bearer $KR" "$PROXY/mcp-rest/tools/list")
has "no-mcp-servers key refused: access_denied" "$LIST_R" 'access_denied'

CALL=$(curl -s -H "Authorization: Bearer $KG" -H 'content-type: application/json' -X POST "$PROXY/mcp-rest/tools/call" -d "{\"server_id\":\"kube\",\"name\":\"pods_list_in_namespace\",\"arguments\":{\"namespace\":\"$NS\"}}")
has "granted key: read call returns the probe pod" "$CALL" 'probe-pod'

CALL=$(curl -s -H "Authorization: Bearer $KN" -H 'content-type: application/json' -X POST "$PROXY/mcp-rest/tools/call" -d "{\"server_id\":\"kube\",\"name\":\"pods_list_in_namespace\",\"arguments\":{\"namespace\":\"$NS\"}}")
has "no-grant key: call refused (access_denied)" "$CALL" 'access_denied'
hasnot "no-grant key: no pod data in the answer" "$CALL" 'probe-pod'

CALL=$(curl -s -H "Authorization: Bearer $KT" -H 'content-type: application/json' -X POST "$PROXY/mcp-rest/tools/call" -d "{\"server_id\":\"kube\",\"name\":\"resources_get\",\"arguments\":{\"apiVersion\":\"v1\",\"kind\":\"Secret\",\"namespace\":\"$NS\",\"name\":\"poc57-secret\"}}")
has "tool outside the key's list refused by the proxy" "$CALL" 'is not allowed for your key'
hasnot "tool outside the key's list: no Secret value" "$CALL" 'POC57-SECRET-VALUE'

# the refused calls never reached the kube server (its log has no call for them)
hasnot "kube server saw no resources_get call from the proxy" "$(cat "$W/km.log")" 'resources_get'

# the proxy's own key list still shows the per-key grants (not allow_all_keys on the server)
SRV=$(curl "${A[@]}" "$PROXY/v1/mcp/server")
echo "server list (name, allow_all_keys as the proxy reports it):"
printf '%s' "$SRV" | python3 -c '
import sys,json
for s in json.load(sys.stdin):
    if s.get("server_name") in ("kube","artifacts"): print("  ", s.get("server_name"), "allow_all_keys=", s.get("allow_all_keys", "(absent)"))'
KUBE_AAK=$(printf '%s' "$SRV" | python3 -c 'import sys,json;print([s.get("allow_all_keys","absent") for s in json.load(sys.stdin) if s.get("server_name")=="kube"][0])')
check "server 'kube' is not allow_all_keys" "$KUBE_AAK" "False"
hasnot "kube server is not reachable by a no-grant key" "$(curl -s -H "Authorization: Bearer $KN" "$PROXY/mcp-rest/tools/list")" '"pods_list_in_namespace"'

[ $FAILED = 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
exit $FAILED
