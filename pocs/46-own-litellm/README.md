# 46-own-litellm (#207)

Question: can zero's LiteLLM (front) serve the models of a user's own LiteLLM (upstream) with only a base URL and a key, and can a sandbox key use them without seeing the upstream key?

## run.sh (host `litellm` binary, no container, no DB)

Upstream on 127.0.0.1:4101 with one fake model (`mock_response`); front on :4100 with `model: litellm_proxy/fake-model, api_base, api_key: os.environ/MINE_KEY`. Result `out.txt`: 5 PASS (front lists `mine/fake-model`, chat answer from upstream, upstream refuses a wrong key, upstream key not in answers).

## container.sh (zero's pinned LiteLLM image + Postgres, Docker compose)

Upstream LiteLLM container published on 127.0.0.1 and the docker bridge address (172.17.0.1:18197); front = zero's proxy shape with DB and master key. Keys per run (`openssl rand`), nothing written to the repo, everything removed at exit.

- `MODE=zero` (default): `gen/` calls zero's own `litellm.EndpointIDs` (GET `<base>/v1/models` with the key) and `litellm.Config`; the front reaches the upstream at `http://172.17.0.1:18197` (`allow_http`). A key minted like zero's `KeyRequest` with models `["mine/fake-model"]`. Result `out-container.txt`: **6 PASS** — key minted, key lists `mine/fake-model`, chat answer from upstream, front refuses a wrong key (401), upstream refuses the sandbox key, upstream key in no sandbox-facing answer.
- `KEYM='"mine/*"'`: the key may call `mine/fake-model` but `/v1/models` lists nothing (`out-keywild.txt`, 5 PASS 1 FAIL). So zero puts the endpoint's ids into the key.
- `MODE=wild` (entry `mine/*` → `litellm_proxy/*`): lists nothing, chat fails (`out-wild.txt`). So zero writes one entry per id.

## Not tested

HTTPS endpoint, a LAN/internet host, opencode in a real sandbox, OpenShell policy (unchanged by design, ADR 0072).
