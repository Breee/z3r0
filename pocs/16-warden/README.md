# PoC 16 — Warden identity, credential injection, policy and audit (#133)

Result (2026-12-18, Warden 0.23.0, image digest `sha256:4e0240e08271e190181f14b37d34151817604696c576182d67f1d208fa4e6d53`): **19/19 local checks pass**.

The script starts a fresh, loopback-only development playground, including its identity provider and bank fixture. It removes its container and temporary sessions on exit. It uses no real service credentials. Set `WARDEN` to the Warden 0.23.0 CLI if it is not on `PATH`; Docker access is required.

```sh
WARDEN=/path/to/warden pocs/16-warden/run.sh
```

Proven:

- short-lived agent and user JWTs without a root token;
- MCP tool discovery filtered by identity and policy, and refusal of a direct call to a hidden tool;
- an allowed MCP call, an argument-condition denial, and a live policy update;
- missing and unsigned credentials refused;
- a second workload cannot act for a user bound to the first workload;
- an allowed and a denied REST request;
- denial audit records contain the workload and role, not the workload JWT.

Not proven here: SPIFFE bundle authentication, GitLab or Kubernetes, git over HTTPS, OpenCode streaming, OpenBao, suspension and revocation, production storage and operations. The playground demonstrates Warden's policy machinery, not those integrations or zero's sandbox-to-Warden path. Those remain #133 work; zero's push gate and workspace lifecycle are unchanged.
