# Warden as the identity broker: evaluation

Scope: issues #491 to #494. Warden v0.23.0 (source HEAD b02b3c73), tested in a
single-node dev-mode server in a scratch container. Each claim below is tagged:

- **[tested]** observed in a live run on the stack's disposable test services
- **[source]** read in Warden's source, not run
- **[docs]** taken from Warden's documentation, not checked
- **[unverified]** not checked

## Summary

Warden can sign a user in once, then mint short-lived, narrow tokens per request
for GitLab, Grafana and Kubernetes. The tokens never reach the caller's sandbox,
since Warden relays the request. GitLab enforces fine-grained scope itself, so
an out-of-scope call is refused by GitLab, not by Warden.

The gaps are real. Grafana OSS cannot give a non-admin user a narrow token,
because Warden must act through an Admin service account. Revocation at lease
end is not verified. Warden's HA, storage and seal behaviour, and the team
(remote control plane) mode, were not tested.

## Test setup

- Warden: `warden server -dev`, v0.23.0, in a scratch container at 127.0.0.1:8600.
  The existing `warden.localhost` deployment was only read; nothing on it changed.
- GitLab: the stack's disposable test instance (19.7.0-ce). A test admin PAT was
  used, and all test users, projects and tokens were revoked or deleted afterwards.
- Grafana 11.6.0 OSS in a scratch container; Kubernetes: a throwaway namespace on
  the kind test cluster. Both removed afterwards.
- The agent is a JWT (ES256) validated by a Warden JWT auth mount; the person's
  credential is a second JWT on a `entity_kind=human` mount.

## GitLab

- **[tested]** Scoped mint: `gitlab/role/gitlab-reader/gateway/api/v4/projects/45`
  returns 200. A fine-grained PAT (`read_project,read_repository`, project 45)
  is minted, owned by the source's user (`root`), with the expiry rounded to a
  day (GitLab's expiry granularity).
- **[tested]** GitLab refuses out-of-scope calls: project 46 gives 403
  `insufficient_granular_scope`; issues need the work-item permission.
- **[tested]** Impersonation (acting as a user): the agent alone is refused
  (401, "a user principal is required"). With a person's JWT in `Authorization`
  and the agent's JWT in `X-Warden-Agent-Token`, Warden minted an impersonation
  token, and GitLab recorded the issue author as that user. The token belongs to
  that user.
- **[tested]** Revocation: a token revoked on the GitLab side is refused by
  Warden on the next call (401 `invalid_token`). An expired person JWT is refused
  with 401 before any mint.
- **[tested]** MCP: GitLab 19.7 exposes `/api/v4/mcp`. It needs the MCP
  permission as a **user** permission (`execute_mcp_tool` in `user_permissions`),
  not a project permission. Through Warden's gateway the MCP initialize returns
  200, and `get_project` works in scope (200) and is denied out of scope
  (`isError` with "[Project: Read]"). This corrects the permission shape implied
  by ADR 0098.
- **[tested]** Warden logs a warning for a PAT stored on a source:
  `keyless_enforcement_level=enforce would refuse this write`. The keyless
  (federated) form is the one that avoids storing the admin token.
- **[unverified]** Revocation at lease end (Warden's own sweep) was not observed
  directly; only the GitLab-side revoke path was.
- **[unverified]** Lifetime of the cached credential and its refresh behaviour.
- **[source]** The impersonation path sends `granular_scopes`; the mapping of
  permission names is in `credential/drivers/gitlab_granular_token.go`.

Blast radius: the source stores a GitLab admin PAT. Any Warden admin, or anyone
who reads the store, can mint tokens for any user. Keyless federation is the way
to remove that stored secret, and it was not tested here.

## Grafana

- **[tested]** Warden mints a service-account token on the source's service
  account (`warden-grafana-viewer-…`, 1h). The gateway returns 200 with that
  account's identity. Revoking the token in Grafana gives 401 on the next call.
- **[tested]** A non-admin Grafana user (Viewer) cannot create service accounts
  or mint tokens: 403, needing `serviceaccounts:create` / `write` / `read`.
- **[tested]** Grafana's RBAC endpoints are absent on OSS 11.6 (404), so a
  per-user narrow role cannot be assigned here.
- **Conclusion:** on OSS, a non-admin user cannot get a narrow Grafana token of
  their own. Warden has to hold an Admin service-account token
  (`serviceaccounts:write`), so the minted token inherits that power. Narrowing
  needs Grafana Enterprise RBAC, or a separate Warden-managed account.
- **[tested]** Warden refuses `http://` Grafana URLs; HTTPS is required.

## Kubernetes (kind)

- **[tested]** A ServiceAccount with `view` in one namespace: `list pods` in that
  namespace is allowed; `secrets`, other namespaces and `create` are denied by
  the API.
- **[tested]** Warden mints a ServiceAccount token through the TokenRequest API
  (`minted Kubernetes ServiceAccount token`, service account `eval-agent`). In
  the gateway: in-scope `pods` 200, out-of-scope `pods` (default) 403, `secrets`
  403.
- **[tested]** The source needs a broker ServiceAccount able to create
  `serviceaccounts/token` for the agent's account, and `get` on it for spec
  verification. Its scope is larger than the agent's.
- **[tested]** `kubernetes_url` must be set on the provider, or the gateway
  returns 500.
- **[unverified]** Kubernetes MCP, zero's relay and agentgateway. Not tested.

## Workspace identity, policy, operations

- **[tested]** Policy is path-based (`<provider>/role/<role>/gateway/*`). Writing
  the wrong path gives 403, which was the most common mistake.
- **[tested]** Virtual groups grant roles by JWT mount, kind and `sub`.
- **[source]** Roles bind a credential spec and policies; the refusal reasons are
  in `core/role_grant.go`.
- **[docs]** SPIFFE/SPIRE JWT-SVID workspace identity: not run.
- **[unverified]** HA, storage (PebbleDB here), seal (static here), and remote
  control plane / exec modes.

## Project health

- **[tested]** GitHub API: about 1,034 commits from `stephnangue`, 54 from
  dependabot, and a handful of others; 199 stars; 8 open issues; created
  2025-11-25.
- **[unverified]** Release cadence and security history (the advisories query
  returned nothing usable); single-maintainer risk is inferred from commit counts.

## Cleanup record

- Test GitLab: projects 45, 46 and 47 and user `wardentest-alice` removed; the
  source admin PAT, the impersonation tokens and the probe tokens revoked. GitLab
  itself had marked projects 45 and 46 for deletion before cleanup.
- Kubernetes: `warden-k8s-eval` namespace deleted.
- Grafana and nginx TLS containers removed; the dev Warden container is still
  running until this report is merged.
- No changes to `warden.localhost`, the z207/z208/z209 VMs, or the existing dev
  Warden server.

## Recommendation

Use Warden for GitLab and Kubernetes now, with the admin source kept off
the agent's path. For Grafana, keep zero's own narrow account until Enterprise
RBAC or a dedicated account is in place. Keep zero's interface so both paths
work: the agent presents its own identity, and a broker returns a narrow token
for one workspace.
