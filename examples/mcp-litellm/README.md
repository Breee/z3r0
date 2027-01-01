# MCP access to LiteLLM: OpenTofu example

Creates a non-admin LiteLLM user and a Grafana MCP server entry, then mints an
example key limited to two Grafana tools. Unproven until run end to end.

## Prerequisites
- A running LiteLLM proxy (`LITELLM_URL`) and its master key.
- A Grafana service account token (Viewer role) for the `mcp-grafana` backend.
- OpenTofu >= 1.11 (`tofu`).

## Steps
```sh
export TF_VAR_litellm_url=https://litellm.example.test
export TF_VAR_litellm_master_key=...   # env only
export TF_VAR_grafana_token=...        # env only
export TF_VAR_state_passphrase=...     # env only; encrypts state and plan
tofu init
tofu apply
# mint the example key (writes 0600 file; not printed)
export LITELLM_MASTER_KEY=$TF_VAR_litellm_master_key LITELLM_URL=$TF_VAR_litellm_url
USER_ID=$(tofu output -raw user_id) ./mint-example-key.sh example-key.txt
KEY_FILE=example-key.txt ./proof.sh
```

## State encryption
State and plan are encrypted (AES-GCM, PBKDF2 key from `TF_VAR_state_passphrase`).
Unproven until run. Never commit state or the passphrase.

## Teardown
```sh
./revoke-example-key.sh example-key.txt
tofu destroy
```
Backends (the Grafana MCP deployment) are defined in the Breee/stack manifests,
not here.
