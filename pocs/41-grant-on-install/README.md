# PoC 41: token grant on the installed identity part (#196)

Question: after `sudo zero install --identity`, does the supervisor of a sandbox
on the installed gateways get a token for its identity? PoC 40 showed the chain
with throwaway gateways only.

Setup: the installed SPIRE server (login user), the installed agents (system
user, one per runtime), the installed gateways `openshell` (podman) and
`openshell-docker` (rootless Docker), OpenShell 0.1.10. Per runtime one
throwaway sandbox with the PoC 40 profile (`token_grant`), one entry made the
way `zero up` makes it, PoC 09 zero-cp as token endpoint on 127.0.0.1:18090.

## Result: 10 PASS, 0 FAIL (2026-11-29)

| Check | podman | docker-rootless |
|---|---|---|
| sandbox without an entry fails closed (502) | pass | pass |
| token granted for the sandbox's identity | pass | pass |
| token endpoint saw `spiffe://openshell.local/openshell/sandbox/<id>` | pass | pass |
| agent sees neither the token nor the identity socket | pass | pass |
| entry removed: request fails closed | pass | pass |

## Findings

- The gateway config line `provider_spiffe_workload_api_socket` written by the
  install works under both runtimes with two different users (agent: system
  user, server: login user).
- A token grant needs endpoints in the provider profile; it cannot be bound by
  `credential_binding` in the sandbox policy (OpenShell docs, providers/profiles:
  "sends HTTP traffic to a matching profile endpoint"). The granted token
  replaces whatever `Authorization` the agent sends.
- A provider cannot be deleted until its sandbox is gone; the delete of a
  sandbox returns before that.

## Limits

Token endpoint is the PoC stand-in, not zero-cp. No consumer of zero (model
key, tool token, forge token) uses the grant yet.

## Run

    pocs/41-grant-on-install/run.sh      # about 2 min, cleans up after itself
