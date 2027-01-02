# MCP access to LiteLLM: OpenTofu example

Creates a non-admin LiteLLM user and the Kubernetes MCP server entry, then mints an
example key limited to a few read-only tools. `proof.sh` checks allowed and refused calls.

## Prerequisite: config.yaml entry (required, not managed here)
The Grafana MCP server must exist in LiteLLM `config.yaml` with a token from an out-of-band
Secret. Do NOT also register it in tofu (that double-registers it). Exact file:
stack `k8s/litellm/values.yaml`, `proxy_config.mcp_servers.grafana`:
```yaml
mcp_servers:
  grafana:
    url: http://mcp-grafana.grafana.svc.cluster.local:8000/mcp
    transport: http
    auth_type: bearer_token
    auth_value: os.environ/MCP_GRAFANA_TOKEN
    allowed_tools: [search_dashboards, list_datasources, query_prometheus]
  gitlab:
    url: https://gitlab.localhost/api/v4/mcp
    transport: http
    auth_type: bearer_token
    auth_value: os.environ/GITLAB_MCP_TOKEN
    allowed_tools: [get_work_item, get_merge_request, list_merge_requests]
```
The stack config allows list_merge_requests; the example key grants only get_work_item and get_merge_request (narrower). GitLab uses an external Reporter service user (read_api + mcp PAT, token in the out-of-band `litellm-env` Secret). `get_issue` does not exist on GitLab 19.7; issues are read via `get_work_item`.

## Steps
```sh
export TF_VAR_litellm_url=https://litellm.localhost
export TF_VAR_litellm_master_key=...        # from the litellm-master-key-secret
export TF_VAR_state_passphrase=...          # any passphrase, kept out of git
export TF_VAR_example_user_email=mcp-example@stack.localhost
tofu init && tofu apply
export LITELLM_URL=$TF_VAR_litellm_url LITELLM_MASTER_KEY=$TF_VAR_litellm_master_key
USER_ID=$(tofu output -raw user_id) ./mint-example-key.sh example-key.txt
KEY_FILE=example-key.txt ./proof.sh
./revoke-example-key.sh example-key.txt
tofu destroy
```

## tofu import note
If the user or kubernetes server already exists (for example after an earlier apply), a
fresh state fails with 409 / "alias already exists". Import them first:
```sh
tofu import litellm_user.mcp_example <user_id>
tofu import litellm_mcp_server.kubernetes <server_id>
```

Write control for GitLab: owner-accepted header-only control. The GitLab token is used only for MCP, and the Reporter is Guest on one test project. GitLab CE 19.7 has no fine-grained PAT permission model, so writes are blocked by the static `X-Gitlab-Mcp-Server-Read-Only: true` header in stack #39, not by the token's identity.
