# PoC 42: model proxy key from the token grant (#196)

Question: can a sandbox reach the model proxy with a key that is granted per
request for its identity, instead of a key stored in OpenShell (ADR 0055,
PoC 20)? And can that be switched on for a running sandbox?

Setup: the installed identity part and the running model proxy (LiteLLM,
127.0.0.1:18096). Per runtime one throwaway sandbox created without a provider,
one entry made the way `zero up` makes it, one proxy key made for it. The key
is known only to the token endpoint (PoC 09 zero-cp, flag `-keys`, on
127.0.0.1:18090). The profile (`profile.yaml`) carries the `token_grant`, the
proxy address and the allowed routes; its provider is made with
`--runtime-credentials` and attached to the running sandbox.

## Result: 20 PASS, 0 FAIL (2026-11-29)

| Check | podman | docker-rootless |
|---|---|---|
| before the provider is attached the proxy is closed | pass | pass |
| attached to the running sandbox: model list answers, no key in the sandbox | pass | pass |
| a key the agent sends itself is replaced by the granted one | pass | pass |
| a path outside the profile's routes is refused (403) | pass | pass |
| token endpoint names `spiffe://openshell.local/openshell/sandbox/<id>` | pass | pass |
| key and placeholder in no environment and no file of the sandbox | pass | pass |
| key withdrawn at the token endpoint: fails closed (502) | pass | pass |
| key back: works again | pass | pass |
| entry removed: fails closed (502) | pass | pass |
| provider detached: proxy closed | pass | pass |

## Findings

- No policy rule is needed: the endpoints and routes of the profile apply once
  the provider is attached. Attach and detach work on a running sandbox.
- OpenShell stores no key for this provider, and the sandbox holds not even a
  placeholder.
- With `cache_ttl: 0s` the token endpoint is asked on every request.

## Limits

Token endpoint is the PoC stand-in, not zero-cp. Client is curl, not opencode
(it needs some key value in its config; any value is replaced). Only two routes
of the proxy are tried.

## Run

    pocs/42-model-key-grant/run.sh      # about 2.5 min, cleans up after itself
