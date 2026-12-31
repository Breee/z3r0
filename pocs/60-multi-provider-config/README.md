# PoC 60: several model providers in one opencode config (ADR 0108)

Question (owner, #547): one workspace must use several providers at once
(e.g. Copilot + LiteLLM + Anthropic). Does opencode do that, how is a model
named, and which fields does the config need?

## Research (read 2026-12-31)

- https://opencode.ai/docs/providers/ : `providers` is an object keyed by the
  provider ID. A model is referred to as `providerID/modelID`. Per provider:
  `env` (credential variables), `settings.baseURL`, `settings.apiKey`,
  `headers`, `body`, `models` (map key = OpenCode model ID, `modelID` = ID
  sent upstream), `discovery`, `canonical`, `package`. The "Endpoint" recipe
  overrides `settings.baseURL` of a catalog provider (e.g. `anthropic`) to send
  it through a proxy. The "LiteLLM" recipe: several proxies in one session each
  get their own provider ID with `canonical: "litellm"`; a model `coder` on two
  proxies appears as `staging/coder` and `production/coder`.
- https://opencode.ai/docs/config/ : `providers` is in the config file; the
  `model` key takes `provider/model`. Project and global configs merge.
- `opencode models --help`, `opencode v2.6.4` (installed binary): the catalog
  lists models as `provider/model`.

## What the PoC shows

`run.sh` starts two stand-in endpoints on localhost (no real keys; fake key
values from the environment) and one opencode config with two providers:
`gateway` (OpenAI-compatible package, stand-in for LiteLLM) and `anthropic`
(catalog provider with `settings.baseURL` overridden).

1. `opencode models` lists both providers' models in one list (`gateway/oai-model-1`, `anthropic/...`).
2. A turn with `-m gateway/oai-model-1` reaches the OpenAI-style stand-in, with
   `Authorization` set and the model sent as the bare ID `oai-model-1`.
3. A turn with `-m anthropic/claude-sonnet-5-5` reaches the Anthropic-style
   stand-in at `/v1/messages`, with `x-api-key` and `anthropic-version` set and
   the model sent as `claude-sonnet-5-5`.

Each provider sends its own credential header to its own base URL. Only the
header name is logged, never the value.

Run: `pocs/60-multi-provider-config/run.sh` (needs `opencode` and `python3`).
Each claim is a PASS/FAIL check in `run.sh`; the script exits 1 on any FAIL. Recorded output: `result.txt` (a real run, 14 PASS, 0 FAIL).

## Limits found while building the PoC

- The Anthropic package requests `POST {baseURL}/messages` (baseURL ends `/v1`)
  and streams: the stand-in must answer `text/event-stream`. Same for the
  OpenAI-style package (`stream: true`).
- Model names in the body are bare IDs, so a relay that routes by provider
  must read the provider from the URL path and the model from the body.
- Not tested: discovery (`discovery`), `canonical`, and `headers` through a
  relay; Copilot's own provider (its token path is in ADR 0029).
