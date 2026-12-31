#!/usr/bin/env bash
# PoC 60: one opencode config, several providers at once (ADR 0108).
# Two stand-in endpoints on localhost; opencode is run with a throwaway HOME.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
work="$(mktemp -d)"; trap 'kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"' EXIT
export POC_LOG="$work/requests.jsonl"; : > "$POC_LOG"
export HOME="$work/home" XDG_CONFIG_HOME="$work/home/.config" XDG_DATA_HOME="$work/home/.local/share" XDG_STATE_HOME="$work/home/.local/state" XDG_CACHE_HOME="$work/home/.cache"
mkdir -p "$XDG_CONFIG_HOME/opencode"
python3 "$here/standin.py" oai 18591 & python3 "$here/standin.py" ant 18592 &
sleep 1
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
echo "== opencode models (both providers listed?)"
opencode models --standalone --print-logs=false 2>/dev/null | sed -n '1,40p' || true
echo "== chat via gateway/oai-model-1"
opencode run --standalone -m gateway/oai-model-1 "say ok" >/dev/null 2>&1 || echo "run gateway failed (exit $?)"
echo "== chat via anthropic/claude-sonnet-5-5"
opencode run --standalone -m anthropic/claude-sonnet-5-5 "say ok" >/dev/null 2>&1 || echo "run anthropic failed (exit $?)"
echo "== requests the stand-ins received (no key values logged)"
cat "$POC_LOG"
