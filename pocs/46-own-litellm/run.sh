#!/bin/sh
# PoC #207: zero-style LiteLLM (front) forwards to a user's own LiteLLM (upstream) with one fake model.
set -u
W=$(mktemp -d); trap 'kill $UP $FR 2>/dev/null; rm -rf "$W"' EXIT
UP_KEY="sk-up-$(openssl rand -hex 12)"; FR_KEY="sk-fr-$(openssl rand -hex 12)"
cat > "$W/up.yaml" <<Y
model_list:
  - model_name: fake-model
    litellm_params: {model: openai/fake, api_key: none, mock_response: "hello from upstream fake-model"}
general_settings: {master_key: os.environ/LITELLM_MASTER_KEY}
litellm_settings: {telemetry: false}
Y
cat > "$W/front.yaml" <<Y
model_list:
  - model_name: "mine/fake-model"
    litellm_params: {model: litellm_proxy/fake-model, api_base: "http://127.0.0.1:4101", api_key: os.environ/MINE_KEY}
general_settings: {master_key: os.environ/LITELLM_MASTER_KEY}
litellm_settings: {telemetry: false}
Y
LITELLM_MASTER_KEY=$UP_KEY litellm --config "$W/up.yaml" --host 127.0.0.1 --port 4101 >"$W/up.log" 2>&1 & UP=$!
LITELLM_MASTER_KEY=$FR_KEY MINE_KEY=$UP_KEY litellm --config "$W/front.yaml" --host 127.0.0.1 --port 4100 >"$W/fr.log" 2>&1 & FR=$!
for p in 4101 4100; do i=0; until curl -sf localhost:$p/health/liveliness >/dev/null; do i=$((i+1)); [ $i -gt 90 ] && { echo "FAIL: port $p not up"; tail "$W"/*.log; exit 1; }; sleep 1; done; done
pass=0; fail=0; ck(){ if eval "$2"; then echo "PASS $1"; pass=$((pass+1)); else echo "FAIL $1"; fail=$((fail+1)); fi; }
M=$(curl -s localhost:4100/v1/models -H "Authorization: Bearer $FR_KEY"); echo "front /v1/models: $M"
ck "front lists mine/fake-model" 'echo "$M" | grep -q "mine/fake-model"'
R=$(curl -s localhost:4100/v1/chat/completions -H "Authorization: Bearer $FR_KEY" -H 'Content-Type: application/json' -d '{"model":"mine/fake-model","messages":[{"role":"user","content":"hi"}]}'); echo "front chat: $R"
ck "answer comes from upstream fake model" 'echo "$R" | grep -q "hello from upstream fake-model"'
ck "upstream log shows the request" 'grep -q "POST /v1/chat/completions\|/chat/completions" "$W/up.log"'
C=$(curl -s localhost:4101/v1/models -H "Authorization: Bearer sk-wrong"); echo "upstream with wrong key: $C"
ck "upstream refuses a wrong key" 'echo "$C" | grep -q '"error"' && ! echo "$C" | grep -q fake-model'
ck "upstream key not in front answers" '! echo "$M$R" | grep -q "$UP_KEY"'
echo "$pass PASS, $fail FAIL"; [ $fail = 0 ]
