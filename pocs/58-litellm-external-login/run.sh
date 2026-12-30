#!/usr/bin/env bash
# PoC 58: native PKCE sign-in and per-key limits against a LiteLLM you control.
# Usage: LITELLM_MASTER_KEY=... pocs/58-litellm-external-login/run.sh https://llm.example.com
# Needs python3. Prints PASS/FAIL per check; the key is never printed.
set -u
B="${1:?base URL, e.g. https://llm.example.com}"
: "${LITELLM_MASTER_KEY:?set the proxy master key in the environment}"
export B
python3 "$(dirname "$0")/check.py"
