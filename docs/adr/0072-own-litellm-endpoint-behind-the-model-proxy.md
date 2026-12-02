---
status: accepted
date: 2026-12-02
deciders: bree
requirements: [Z-INV-1, Z-INV-4]
---

# 0072 — The user's own LiteLLM is an endpoint behind zero's model proxy

## Context

#207: a user runs their own LiteLLM (LAN or internet) and wants every workspace's agent to use its models, treated like the built-in providers (ADR 0049, 0056).

PoC 46 (`pocs/46-own-litellm/`):

- `run.sh` (host `litellm`): a front with `model: litellm_proxy/<id>`, `api_base`, `api_key: os.environ/X` serves the upstream's fake model; 5 PASS.
- `container.sh` (zero's pinned LiteLLM image and Postgres, zero's config shape, a key minted like `KeyRequest`): the key lists and calls `mine/fake-model`, a wrong key is refused, the upstream refuses the sandbox key, the upstream key is in no sandbox-facing answer; 6 PASS.
- A key limited to `mine/*` may call `mine/fake-model` but `/v1/models` lists nothing (`out-keywild.txt`). A wildcard entry `mine/*` → `litellm_proxy/*` serves nothing (`out-wild.txt`). So zero writes one entry per model and puts the model names into the key.

## Decision

1. Declared once, in zero's global config, one entry per endpoint:
   `endpoints: [{name, base_url, allow_http}]`. `name` is `[a-z0-9]{1,20}` and no built-in provider. Its key is a command in `provider_keys.<name>` (the same store as other provider keys, ADR 0056; never in a file of zero).
2. Workspaces list its models as `<name>/<id>` or `<name>/*`, like a provider.
3. Models are listed at proxy start: `GET <base_url>/v1/models` with the key. zero writes one `model_list` entry per id: `model_name: <name>/<id>`, `model: litellm_proxy/<id>`, `api_base`, `api_key: os.environ/ZERO_ENDPOINT_<NAME>_KEY`. A sandbox key gets the listed ids in place of `<name>/*`. A model added at the endpoint appears after the next proxy start (`zero up` of a workspace with a changed key or config; `zero models`).
4. `base_url` must be `https://`. `http://` is refused unless the entry says `allow_http: true` (the user's decision, e.g. a LAN host); loopback hosts are refused: the proxy runs in a container where they name the container itself.
5. Policy: the sandbox's rules do not change. It still reaches only zero's proxy at its routes; the endpoint host is in no sandbox rule. The proxy container reaches the endpoint (it has no egress rule today, as for the built-in providers).
6. The sandbox sees nothing new: its own proxy key (or grant) and the model names. The endpoint key lives only in the proxy container's environment.
7. `zero doctor` checks per endpoint that `GET /v1/models` answers with the key.

## Consequences

- Same grant, logs and policy path as the built-in providers.
- Model list is a snapshot of proxy start.
- Not shown in the PoC: an HTTPS endpoint and opencode in a sandbox using an endpoint model.
