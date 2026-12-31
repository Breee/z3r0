#!/usr/bin/env bash
# PoC 60: one opencode config, several providers at once (ADR 0108).
# Two stand-in endpoints on localhost; opencode runs with a throwaway HOME.
# Every claim is an explicit PASS/FAIL check; exits 1 on any FAIL.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"
trap 'kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"' EXIT
export POC_LOG="$work/requests.jsonl"; : > "$POC_LOG"
export HOME="$work/home" XDG_CONFIG_HOME="$work/home/.config" XDG_DATA_HOME="$work/home/.local/share" XDG_STATE_HOME="$work/home/.local/state" XDG_CACHE_HOME="$work/home/.cache"
mkdir -p "$XDG_CONFIG_HOME/opencode"

FAILS=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; FAILS=$((FAILS + 1)); }
check() { # check "<label>" <command...>
  local label="$1"; shift
  if "$@" >/dev/null 2>&1; then pass "$label"; else fail "$label"; fi
}

python3 "$here/standin.py" oai 18591 & python3 "$here/standin.py" ant 18592 &
for p in 18591 18592; do
  for _ in $(seq 50); do
    python3 -c "import socket,sys; socket.create_connection(('127.0.0.1',$p),0.2).close()" 2>/dev/null && break
    sleep 0.1
  done
done

# Fake keys, one per provider: the names are what opencode reads from env.
export FAKE_OAI_KEY=fake-oai-key-not-real FAKE_ANT_KEY=fake-ant-key-not-real
cat > "$XDG_CONFIG_HOME/opencode/opencode.json" <<'JSON'
{
  "$schema": "https://opencode.ai/config.json",
  "model": "gateway/oai-model-1",
  "providers": {
    "gateway": {
      "name": "Gateway (stand-in for LiteLLM)",
      "env": ["FAKE_OAI_KEY"],
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": { "baseURL": "http://127.0.0.1:18591/v1" },
      "models": { "oai-model-1": { "name": "oai model 1" } }
    },
    "anthropic": {
      "env": ["FAKE_ANT_KEY"],
      "settings": { "baseURL": "http://127.0.0.1:18592/v1" }
    }
  }
}
JSON
cd "$work"

# 1. Model list: both providers' models in one list.
models="$work/models.txt"
opencode models --standalone --print-logs=false > "$models" 2>/dev/null || true
check "model list has gateway/oai-model-1" grep -qx "gateway/oai-model-1" "$models"
check "model list has an anthropic/ model" grep -q "^anthropic/" "$models"

# 2. Each provider's chat turn reaches its own stand-in.
opencode run --standalone -m gateway/oai-model-1 "say ok" >"$work/run-oai.log" 2>&1 \
  && pass "turn via gateway/oai-model-1 exits 0" || fail "turn via gateway/oai-model-1 exits 0"
opencode run --standalone -m anthropic/claude-sonnet-5-5 "say ok" >"$work/run-ant.log" 2>&1 \
  && pass "turn via anthropic/claude-sonnet-5-5 exits 0" || fail "turn via anthropic/claude-sonnet-5-5 exits 0"

# 3-5. Assertions on what the stand-ins recorded (python reads the JSON lines).
python3 - "$POC_LOG" "$FAKE_OAI_KEY" "$FAKE_ANT_KEY" <<'PY' || FAILS=$((FAILS + 1))
import json, sys
log, keys = sys.argv[1], sys.argv[2:]
recs = [json.loads(l) for l in open(log) if l.strip()]
oai = [r for r in recs if r["stand_in"] == "oai"]
ant = [r for r in recs if r["stand_in"] == "ant"]
bad = 0
def check(label, ok):
    global bad
    print(("PASS " if ok else "FAIL ") + label)
    bad += 0 if ok else 1
# Base URLs: each provider's requests reached its own stand-in at its own path.
check("gateway requests reached the OpenAI-style stand-in (>=1)", len(oai) >= 1)
check("anthropic requests reached the Anthropic-style stand-in (>=1)", len(ant) >= 1)
check("OpenAI-style requests use POST /v1/chat/completions",
      oai and all(r["method"] == "POST" and r["path"] == "/v1/chat/completions" for r in oai))
check("Anthropic-style requests use POST /v1/messages",
      ant and all(r["method"] == "POST" and r["path"] == "/v1/messages" for r in ant))
# Auth header per provider.
check("OpenAI-style requests carry Authorization and no x-api-key",
      oai and all(r["authorization"] and not r["x_api_key"] for r in oai))
check("Anthropic-style requests carry x-api-key and no Authorization",
      ant and all(r["x_api_key"] and not r["authorization"] for r in ant))
check("Anthropic-style requests carry anthropic-version",
      ant and all(r["anthropic_version"] for r in ant))
# Bare model IDs in the body.
check("OpenAI-style model is bare oai-model-1",
      oai and all(r["model"] == "oai-model-1" for r in oai))
check("Anthropic-style model is bare claude-sonnet-5-5 (provider prefix stripped)",
      any(r["model"] == "claude-sonnet-5-5" for r in ant) and all(r["model"] and "/" not in r["model"] for r in ant))
# No key value logged.
raw = open(log).read()
check("no key value appears in the recorded requests", not any(k and k in raw for k in keys))
sys.exit(1 if bad else 0)
PY

echo "== result: $FAILS failing check group(s)"
[ "$FAILS" -eq 0 ]
