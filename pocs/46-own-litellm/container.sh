#!/bin/sh
# PoC #207, part 2: zero's proxy container (same image, DB and config shape as
# internal/model/litellm) with one entry per model of the user's LiteLLM;
# a sandbox-style virtual key limited to mine/* lists and calls it.
set -u
cd "$(dirname "$0")"
P=zero-poc46; W=$(mktemp -d)
trap 'docker compose -p $P -f "$W/compose.yaml" down -v >/dev/null 2>&1; rm -rf "$W"' EXIT
export UP_KEY="sk-up-$(openssl rand -hex 12)" FR_KEY="sk-fr-$(openssl rand -hex 12)" PG="$(openssl rand -hex 12)"
IMG=ghcr.io/berriai/litellm@sha256:1050d2c9ca58399de9cd51df6eb503812af697717f54d2f08c1c30589c75e1f7
cat > "$W/up.yaml" <<Y
model_list:
  - model_name: fake-model
    litellm_params: {model: openai/fake, api_key: none, mock_response: "hello from upstream fake-model"}
general_settings: {master_key: os.environ/LITELLM_MASTER_KEY}
litellm_settings: {telemetry: false}
Y
cat > "$W/compose.yaml" <<Y
services:
  db:
    image: docker.io/library/postgres@sha256:f9cf3e1f0066f0eb0c48707d864f0ac5941e9ff454a072077d97a4d278d07d73
    environment: {POSTGRES_USER: litellm, POSTGRES_DB: litellm, POSTGRES_PASSWORD: "\${PG}"}
    healthcheck: {test: ["CMD", "pg_isready", "-U", "litellm"], interval: 2s, retries: 30}
  upstream:
    image: $IMG
    command: ["--config", "/app/config.yaml", "--port", "4000"]
    environment: {LITELLM_MASTER_KEY: "\${UP_KEY}"}
    volumes: ["./up.yaml:/app/config.yaml:ro"]
    ports: ["127.0.0.1:18197:4000", "${GW:-172.17.0.1}:18197:4000"]
  models:
    image: $IMG
    command: ["--config", "/app/config.yaml", "--port", "4000"]
    environment:
      LITELLM_MASTER_KEY: \${FR_KEY}
      DATABASE_URL: postgresql://litellm:\${PG}@db:5432/litellm
      ZERO_ENDPOINT_MINE_KEY: \${UP_KEY}
    volumes: ["./front.yaml:/app/config.yaml:ro"]
    ports: ["127.0.0.1:18196:4000"]
    depends_on: {db: {condition: service_healthy}}
Y
up() { i=0; until curl -sf localhost:$1/health/liveliness >/dev/null; do i=$((i+1)); [ $i -gt 150 ] && { echo "FAIL: $1 not up"; docker compose -p $P -f "$W/compose.yaml" logs --tail 20; exit 1; }; sleep 2; done; }
# 1. upstream first: zero lists its models with the key (as at proxy start)
echo "general_settings: {master_key: os.environ/LITELLM_MASTER_KEY}" > "$W/front.yaml"
docker compose -p $P -f "$W/compose.yaml" up -d upstream >/dev/null 2>&1; up 18197
IDS=$(curl -s localhost:18197/v1/models -H "Authorization: Bearer $UP_KEY" | grep -o '"id":"[^"]*"' | cut -d'"' -f4)
echo "upstream ids: $IDS"
# 2. zero's config. MODE=zero: written by zero's code (gen/, endpoint at the
# docker bridge address, allow_http); MODE=ids: same shape by hand; MODE=wild: one mine/* entry
MODE=${MODE:-zero}; [ "$MODE" = wild ] && IDS='*'
if [ "$MODE" = zero ]; then (cd ../.. && go run ./pocs/46-own-litellm/gen "http://${GW:-172.17.0.1}:18197") > "$W/front.yaml" || { echo "FAIL gen"; exit 1; }
else { echo "model_list:"; for id in $IDS; do printf '  - model_name: "mine/%s"\n    litellm_params:\n      model: "litellm_proxy/%s"\n      api_base: "http://upstream:4000"\n      api_key: os.environ/ZERO_ENDPOINT_MINE_KEY\n' "$id" "$id"; done
  printf 'general_settings:\n  master_key: os.environ/LITELLM_MASTER_KEY\n  require_key_mcp_access_defined: true\nlitellm_settings:\n  telemetry: false\n  check_provider_endpoint: true\n'; } > "$W/front.yaml"; fi
cat "$W/front.yaml"
docker compose -p $P -f "$W/compose.yaml" up -d >/dev/null 2>&1; up 18196
pass=0; fail=0; ck(){ if eval "$2"; then echo "PASS $1"; pass=$((pass+1)); else echo "FAIL $1"; fail=$((fail+1)); fi; }
# 3. a sandbox key as zero mints it (KeyRequest shape); KEYM= its models (default the expanded id)
K=$(curl -s localhost:18196/key/generate -H "Authorization: Bearer $FR_KEY" -H 'Content-Type: application/json' \
  -d "{\"key_alias\":\"zero-poc\",\"models\":[${KEYM:-\"mine/fake-model\"}],\"object_permission\":{\"mcp_servers\":[\"no-mcp-servers\"]}}" | grep -o '"key":"[^"]*"' | cut -d'"' -f4)
ck "virtual key minted" '[ -n "$K" ]'
M=$(curl -s localhost:18196/v1/models -H "Authorization: Bearer $K"); echo "sandbox key /v1/models: $M"
ck "sandbox key lists mine/fake-model" 'echo "$M" | grep -q "mine/fake-model"'
R=$(curl -s localhost:18196/v1/chat/completions -H "Authorization: Bearer $K" -H 'Content-Type: application/json' -d '{"model":"mine/fake-model","messages":[{"role":"user","content":"hi"}]}'); echo "sandbox key chat: $R"
ck "answer comes from upstream fake model" 'echo "$R" | grep -q "hello from upstream fake-model"'
X=$(curl -s localhost:18196/v1/models -H "Authorization: Bearer sk-wrong"); echo "front with wrong key: $X"
ck "front refuses a wrong key" '! echo "$X" | grep -q fake-model'
U=$(curl -s localhost:18197/v1/models -H "Authorization: Bearer $K"); echo "upstream with sandbox key: $U"
ck "upstream refuses the sandbox key" '! echo "$U" | grep -q fake-model'
ck "upstream key not in any sandbox-facing answer" '! echo "$M$R$X$K" | grep -q "$UP_KEY"'
echo "$pass PASS, $fail FAIL"; [ $fail = 0 ]
