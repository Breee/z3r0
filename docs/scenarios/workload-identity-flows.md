# Workload identity flows (ADR 0093 examples)

Status: **design, not run output.** Nothing in this document has been executed as shown. Every command and YAML block is the intended shape from ADR 0093. Where the shape is not settled it says `open (#354)` or `open (#355)`, and the list at the end names what is not verified.

Decisions live in [ADR 0093](../adr/0093-one-workload-identity-architecture-for-local-team-and-kubernetes-modes.md). This file holds the examples only.

## How to read a step

Each step shows three things:

* **CLI**: the command the user or admin types.
* **YAML**: the equivalent config. zero accepts config through the CLI and through YAML. The CLI writes the same keys.
* **Who**: the file, its owner, and who reads it.

Ownership rule (ADR 0073 rule 2, Z-INV-1): root reads only root-owned host files. `/etc/zero/setup.yaml` and the files it names are owned by root and not writable by group or others. The user's `~/.config/zero` is the user's and holds no host decisions.

## The SPIFFE ID and the names used below

```
spiffe://<trust domain>/zero/ws/<workspace ID>/sb/<sandbox ID>
```

Examples in this file use:

| name | value | source |
|---|---|---|
| mode A trust domain | `openshell.local` | ADR 0073 default, ADR 0068 |
| mode B trust domain | `team.example` | example team; stack test uses `stack.localhost` |
| workspace ID of bob's workspace | `z-3f9a2c7e1b04` | ADR 0077 (`z-` + 12 hex) |
| sandbox ID | `sb-7d21` | OpenShell sandbox ID (illustrative) |
| user | `bob` | example |

---

## Common table

| topic | mode A (local agents, local SPIRE) | mode B (local agents, team SPIRE) | mode C (remote agents, k8s, team SPIRE) |
|---|---|---|---|
| node attestor | `x509pop`, local CA (ADR 0068) | `x509pop`, agent cert signed by team CA, issued at enrolment | `k8s_psat`, projected SA token of the executor pod (new, ADR 0093 §2) |
| workload attestor | `docker:label:...` or `unix`/podman label selectors (PoC 40, see "not verified") | same, on the user host | k8s workload attestor (pod/SA selectors) |
| registrar | zero on the laptop, local server socket | zero on the user host, team API, scoped registrar identity (ADR 0093 §3) | open (#354): executor, SPIRE controller manager, or zero |
| node pinning | the agent's node ID is its x509pop SPIFFE ID; entries pin it as `parentID` | same; `parentID` = the node ID of bob's agent | `parentID` = node ID of the executor's agent (k8s_psat) |
| JWT keys | local bundle, read by local consumers only (ADR 0093 §4 option 1) | team `oidc-discovery`; Warden `jwt` mount per issuer, `bound_audiences`, `bound_issuer` | as B |
| audience of a sandbox JWT-SVID | `warden` for Warden; zero-cp reads local | `warden` (required by the mount) | `warden` |
| revocation | `zero pause` / `zero rm` deletes the entry; token dies in ≤ 60 s (Z-INV-6) | same; plus `sudo zero install --leave` (agent cert revoked, node evicted) | entry delete by the registrar; executor pod removal ends the agent |
| SVID lifetime | token 60 s (PoC 40) | token 60 s; agent cert 30 days (design) | token 60 s; psat per pod |

---

## Mode A: local agents, local SPIRE

Single user, one laptop. The SPIRE server and agent run on the host. No team server, no bundle from anyone else.

### A1. Install

Admin-free for the user; host setup needs root once.

**CLI**

```sh
sudo zero install --identity
```

**YAML** (`/etc/zero/setup.yaml`; zero writes it with comments when absent, ADR 0074 rule 2)

```yaml
identity:
  enabled: true
  trust_domain: openshell.local
  # no external: local CA, x509pop
```

**Who**: `/etc/zero/setup.yaml` owned by root, mode 0644. Read by root (`zero install`) and by the service user through the path zero writes to `/var/lib/zero/paths`. Not in `~/.config/zero`.

What SPIRE does (design):

* The local CA key is created for the system user and kept in its state dir, not readable by the agent process.
* The SPIRE server starts with trust domain `openshell.local` and the `x509pop` node attestor using the local CA.
* The agent's certificate is signed by the local CA. The agent's node SPIFFE ID is `spiffe://openshell.local/spire/agent/x509pop/<sha1 of cert>`.
* Orphans of the old prefix `openshell/sandbox/` are swept (ADR 0093 §1, rollout step 1).

### A2. Start a workspace

**CLI**

```sh
zero up dev          # workspace "dev"; zero creates the sandbox and its entry
```

**YAML** (`~/.config/zero/workspaces.d/dev.yaml`, the user's file, ADR 0074)

```yaml
# managed by zero; entries zero writes explain themselves
name: dev
id: z-3f9a2c7e1b04          # fixed ID, ADR 0077; zero writes it, never changes it
identity:
  mode: local               # open (#354/#355): how the mode is set per workspace
```

**Who**: `~/.config/zero/workspaces.d/dev.yaml`, owner the user. Read by the user's zero.

What SPIRE does (design), one entry per sandbox:

```sh
# issued by zero through the local server socket (what zero runs, design)
spire-server entry create \
  -parentID spiffe://openshell.local/spire/agent/x509pop/<agent sha1> \
  -spiffeID spiffe://openshell.local/zero/ws/z-3f9a2c7e1b04/sb/sb-7d21 \
  -selector docker:label:openshell.ai/managed-by:openshell \
  -selector docker:label:openshell.ai/sandbox-id:sb-7d21
```

The selectors are the Docker ones from PoC 40. The podman selector is `openshell.managed:true` (PoC 40 found the wrong selector gives `registered=false`). See "not verified".

SVID claims (design): `sub` = `spiffe://openshell.local/zero/ws/z-3f9a2c7e1b04/sb/sb-7d21`. Consumers local to the host (zero-cp, the gateway) verify against the local bundle (ADR 0093 §4 option 1). Warden does not mount this issuer.

### A3. zero-cp fetches a token

zero-cp on the host calls the local SPIRE socket, gets a JWT-SVID with `aud=zero-cp` (design), and names the sandbox by its SPIFFE ID. The agent never sees the token or the socket (PoC 40 checks).

**CLI**: no user command; it is part of `zero up`.

**YAML**: none (the audience is hard-coded in zero-cp per consumer; design).

### A4. Pause and remove

**CLI**

```sh
zero pause dev
zero rm dev
```

**YAML**: removing the workspace entry from `workspaces.d/dev.yaml` is the same as `zero rm`. Not preferred; the CLI does both steps.

What SPIRE does (design): `zero pause` deletes the sandbox entry (`spire-server entry delete -entryID <id>`), so no new SVID is issued. The current token expires in ≤ 60 s (Z-INV-6). `zero rm` also removes the sandbox. The orphan list from `zero ls` shows any entry left behind.

### A5. Check

**CLI**

```sh
zero doctor
```

**YAML**: none. `zero doctor` prints the setup it reads:

```text
identity: enabled
trust domain: openshell.local (default)
node attestor: x509pop (local CA)
external: none
consumers reading local bundle: zero-cp, gateway
```

This output is design text, not run output.

---

## Mode B: local agents, team SPIRE

The user's laptop runs the agents. The team runs one SPIRE server and the registration service. Bob is the example user.

### B0. Team admin setup (once, cluster side)

The team operator sets up the SPIRE server, the enrolment service, the registration service and Warden. Team-side YAML lives in the team's GitOps repo (stack-like). The team's root and cluster config are not on the laptop.

**SPIRE server values** (team repo, `spire/values.yaml`, design):

```yaml
# SPIRE server: trust domain and node attestors
server:
  trustDomain: team.example
  nodeAttestor:
    x509pop:
      enabled: true
      # CA that signs agent certificates; issued by the enrolment service (section B1)
      caBundle: /run/secrets/team-agent-ca.pem
    k8s_psat:
      enabled: true               # for mode C, cluster prod (section C1)
      clusters:
        prod:
          serviceAccountAllowList: ["zero:executor"]
  oidcDiscoveryProvider:
    enabled: true
    issuer: https://oidc-discovery.team.example
```

**Registration service config** (team repo, design). It decides which workspace IDs a caller may register. Who may register what: the workspace membership source is the team config (ADR 0089, `team.yaml`, section B0.1).

```yaml
registration:
  listen: :8443
  membershipSource: team-config   # ADR 0089 git repo; checked on every call
  parentFrom: caller-node-id      # the parent is the caller's node, never a request field
  spiffePrefix: spiffe://team.example/zero/ws/
```

**Warden** (team repo, design; field names verified in rollout step 2, not assumed). The bootstrap block follows the stack's style.

```hcl
# Warden: JWT auth mount for the team issuer (one mount per issuer, ADR 0093 §4)
auth "jwt" "team" {
  jwks_url         = "https://oidc-discovery.team.example/keys"
  oidc_discovery_url = "https://oidc-discovery.team.example"
  bound_issuer     = "https://oidc-discovery.team.example"   # equals the real jwt_issuer
  bound_audiences  = ["warden"]                               # required, no mount without it
  user_claim       = "sub"
}

role "z-3f9a2c7e1b04" {
  auth_mount       = "team"
  bound_subject    = "spiffe://team.example/zero/ws/z-3f9a2c7e1b04/sb/*"
  policy           = "z-3f9a2c7e1b04"   # policy text from the workspace config (ADR 0082), same in every mode
}
```

Warden role per workspace: created by the team when the workspace is enrolled (section B0.1), not by bob.

#### B0.1 Team config: `team.yaml` (team config git repo, ADR 0089)

This is the file the registration service and the admin commands read. It is in the team config repo, reviewed by MR.

```yaml
# team.yaml: identity and credentials for the team (design; key names open, see the team issue)
identity:
  trust_domain: team.example
  enrol: https://zero.team.example/enrol        # enrolment service (section B1)
  registration: https://zero.team.example/register
credentials:
  warden: https://warden.team.example           # Warden endpoint for credential grants
workspaces:
  - id: z-3f9a2c7e1b04
    name: dev
    owner: bob                                   # membership source for the registration service
```

**CLI** (admin, design; `zero team` is a new command, see the "zero team" issue)

```sh
zero team identity set --trust-domain team.example --enrol https://zero.team.example/enrol
zero team workspace add --id z-3f9a2c7e1b04 --owner bob
```

Each command edits `team.yaml` and opens an MR; nothing is applied without review (ADR 0089).

### B1. Bob joins a machine: `sudo zero install --join`

**CLI** (on bob's laptop)

```sh
sudo zero install --join https://zero.team.example/enrol
```

Flow (design):

1. zero starts a device-code login to the team's identity provider (Pocket ID on the stack). Bob opens the URL and enters the code. Open: Pocket ID device-code support (not verified).
2. zero generates the agent's private key **on the laptop**, in root's state dir (`/var/lib/zero/identity/agent.key`, mode 0600). The key never leaves the host.
3. zero creates a CSR for that key, with the subject bound to bob's login (`sub` from the login token).
4. The enrolment service checks the login, signs the CSR with the team agent CA, and returns a **30-day** agent certificate.
5. The enrolment service writes a node record for bob's agent: node ID `spiffe://team.example/spire/agent/x509pop/<sha1>`, owner `bob`, machine name. Only the owner of the node record can use it (second user cannot reuse it, #355).
6. zero writes the setup file and the cert files (root-owned) and runs the agent install.

**YAML** (`/etc/zero/setup.yaml`, the result, root-owned, mode 0644; the key names are the ADR's)

```yaml
identity:
  enabled: true
  external:
    address: spire.team.example:443
    trust_domain: team.example
    bundle: /etc/zero/identity/team-bundle.pem
    agent_cert: /etc/zero/identity/agent.pem
    agent_key: /etc/zero/identity/agent.key
    enrol: https://zero.team.example/enrol
```

**Who**: `/etc/zero/setup.yaml` owned by root, mode 0644. `/etc/zero/identity/` owned by root; `agent.key` mode 0600. Read by root (install, agent start) and by the service user only through the paths zero writes to `/var/lib/zero/paths`. Bob's `~/.config/zero` is not touched.

Admin alternative (MDM, no login on the host): the admin writes the same YAML, places `agent.pem` and `agent.key` by hand, then runs:

```sh
sudo zero install
```

**Who**: the admin (root on the laptop) writes `/etc/zero/setup.yaml` and the cert files, both root-owned.

What SPIRE does (design): the agent starts, attests with x509pop using `agent.pem`, and gets its node SPIFFE ID. The node record (step 5) is the owner link.

### B2. Start a workspace through the registration service: `zero up`

**CLI** (bob)

```sh
zero up dev
```

**YAML** (bob's `~/.config/zero/workspaces.d/dev.yaml`, unchanged from mode A except the mode)

```yaml
name: dev
id: z-3f9a2c7e1b04
identity:
  mode: team                 # open (#354/#355): how the mode is chosen per workspace
  remote: https://zero.team.example/register   # open: the key name; see the team issue
```

**Who**: bob's `workspaces.d/dev.yaml`, owner bob, read by bob's zero.

What happens (design):

1. zero on bob's laptop calls the registration service with bob's login token and the workspace ID `z-3f9a2c7e1b04`. It does not send a SPIFFE ID, a parent or a selector: those are decided by the service.
2. The service checks membership: is `bob` the owner of `z-3f9a2c7e1b04` in `team.yaml`? If not, it refuses and logs the call.
3. The service sets `parentID` to **bob's node ID** (from the node record, step B1.5). The parent is the caller's node, never a field of the request.
4. The service creates the entry on the team SPIRE server:

```sh
spire-server entry create \
  -parentID spiffe://team.example/spire/agent/x509pop/<bob node sha1> \
  -spiffeID spiffe://team.example/zero/ws/z-3f9a2c7e1b04/sb/sb-7d21 \
  -selector docker:label:openshell.ai/managed-by:openshell \
  -selector docker:label:openshell.ai/sandbox-id:sb-7d21
```

5. bob's agent asks for the SVID of the sandbox. The sandbox's JWT-SVID has:

```text
sub: spiffe://team.example/zero/ws/z-3f9a2c7e1b04/sb/sb-7d21
aud: warden
iss: https://oidc-discovery.team.example
exp: now + 60 s
```

6. zero-cp (or the gateway) sends the token to Warden. Warden checks the signature against the team JWKS, `aud` = `warden`, `iss` = `bound_issuer`, and `sub` matches `bound_subject` of role `z-3f9a2c7e1b04`. Warden returns the credential that the policy allows.

Pinning (design): the entry is pinned to bob's node ID in `parentID`. A different node (another laptop of bob's, or another user's) cannot use the entry. Open: whether the pin holds across an agent cert renewal (not verified, see the list).

### B3. Renewal (automatic, design)

The agent cert is valid for 30 days. Before expiry the agent asks the enrolment service for a new cert with the same key and the same node record (the login token is needed; zero refreshes it with bob's session). The node SPIFFE ID stays the same if the key is kept, so the entries keep their `parentID`. Open: confirm the node ID stays stable on renewal (not verified).

Renewal failure is visible: `zero doctor` shows `agent cert: expires in N days`; with less than 3 days it warns.

### B4. Pause and remove

**CLI**

```sh
zero pause dev
zero rm dev
```

What happens (design): `zero pause` deletes the sandbox entry through the registration service (`spire-server entry delete -entryID <id>`, done by the service, not by bob's machine). No new SVID; the token dies in ≤ 60 s (Z-INV-6). `zero rm` also clears bob's local sandbox.

### B5. Certificate expiry

If bob's agent cert expires and renewal did not happen (laptop off for 30 days, login expired):

* The agent cannot attest; the node is gone for the SPIRE server; existing SVIDs expire in ≤ 60 s.
* Warden refuses new tokens; `zero up` fails with a clear error (`identity: agent cert expired, run: sudo zero install --join ...`).
* Fix: bob logs in again with `sudo zero install --join https://zero.team.example/enrol`, which issues a new cert for the same node record.

### B6. User leaves the team

Admin side (design):

```sh
zero team workspace remove --id z-3f9a2c7e1b04 --owner bob   # MR to team.yaml
zero team user remove bob                                    # MR to team.yaml
```

YAML change in `team.yaml` (MR reviewed, ADR 0089):

```yaml
workspaces:
  - id: z-3f9a2c7e1b04
    name: dev
    owner: carol              # transferred, or removed
```

What SPIRE does (design):

1. The registration service sees bob is not a member: it deletes all entries whose `parentID` is bob's node IDs (or whose SPIFFE ID is under bob's workspaces).
2. The enrolment service revokes bob's agent cert (the team agent CA publishes a revocation for the serial); the SPIRE server evicts the node (`spire-server agent ban` or the equivalent; open, not verified).
3. The laptop's agent cannot attest again. Existing tokens die in ≤ 60 s.

On the laptop, bob (or the admin) runs:

```sh
sudo zero install --leave            # removes identity.external, cert files; open: command name
```

**YAML**: `identity.external` removed from `/etc/zero/setup.yaml`; `identity.enabled: true` stays if the machine keeps mode A.

---

## Mode C: remote agents on Kubernetes, team SPIRE

The agent executor runs in a pod on the team's cluster. It creates sandbox pods for users. The SPIRE agent runs as a DaemonSet. Not built; this is the target shape. The registrar is open (#354). Two options are shown.

### C1. DaemonSet: SPIRE agent with `k8s_psat`

**CLI**: none for the user. The admin applies the team manifest through GitOps.

**YAML** (team repo, `spire/agent-daemonset.yaml`, design; the k8s_psat node attestor is new, ADR 0093 §2)

```yaml
# SPIRE agent DaemonSet on cluster prod
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: spire-agent
  namespace: spire
spec:
  selector:
    matchLabels: {app: spire-agent}
  template:
    metadata:
      labels: {app: spire-agent}
    spec:
      serviceAccountName: spire-agent
      containers:
        - name: spire-agent
          image: ghcr.io/spiffe/spire-agent:1.12.4
          args: ["-config", "/run/spire/config/agent.conf"]
          volumeMounts:
            - {name: spire-agent-socket, mountPath: /run/spire/sockets}
      volumes:
        - name: spire-agent-socket
          hostPath: {path: /run/spire/sockets, type: DirectoryOrCreate}
```

Agent config (design, in the same ConfigMap):

```hcl
agent {
  trust_domain = "team.example"
  server_address = "spire.team.example"
  server_port = "443"
}
plugins {
  NodeAttestor "k8s_psat" {
    plugin_data {
      cluster = "prod"
    }
  }
  WorkloadAttestor "k8s" {
    plugin_data {
      skip_kubelet_verification = false
    }
  }
}
```

**Who**: the team's GitOps repo; the cluster admin owns it. The executor reads nothing from here.

What SPIRE does (design): the agent's pod projected service account token is verified by the cluster's API server; the SPIRE server trusts cluster `prod` by its `k8s_psat` config (section C1 values). The node ID is `spiffe://team.example/spire/agent/k8s_psat/prod/<node uid>`.

### C2. Executor creates a pod for a user's workspace

**CLI** (user, through the executor API; design)

```sh
zero up dev --executor https://executor.team.example
```

**YAML** (bob's `workspaces.d/dev.yaml`)

```yaml
name: dev
id: z-3f9a2c7e1b04
identity:
  mode: remote
  remote: https://executor.team.example       # open: the key name; see the team issue
```

**Who**: bob's `workspaces.d/dev.yaml`; read by bob's zero.

What the executor does (design): it creates a sandbox pod in namespace `zero-ws`, with labels set by the executor only (see option (b)) and a service account for the sandbox.

Sandbox pod (design; labels from the executor):

```yaml
apiVersion: v1
kind: Pod
metadata:
  name: sb-7d21
  namespace: zero-ws
  labels:
    zero/ws: z-3f9a2c7e1b04          # set by the executor, not by the user
    zero/sb: sb-7d21
    openshell.ai/managed-by: openshell
    openshell.ai/sandbox-id: sb-7d21
spec:
  serviceAccountName: sb-7d21
  containers:
    - name: sandbox
      image: ghcr.io/zero/sandbox:dev
```

### C3. Entry: option (a) registration service

The executor (or zero-cp) calls the registration service, which creates the entry. Same service as mode B (section B0, B2), with the parent set to the **executor node's** node ID (k8s_psat), not a user's laptop.

```sh
spire-server entry create \
  -parentID spiffe://team.example/spire/agent/k8s_psat/prod/<node uid> \
  -spiffeID spiffe://team.example/zero/ws/z-3f9a2c7e1b04/sb/sb-7d21 \
  -selector k8s:ns:zero-ws \
  -selector k8s:pod-name:sb-7d21
```

YAML: none on the cluster side; the registration service config (section B0) lists `membershipSource`. The check is the same as B2: the caller's workspaces only.

### C3b. Entry: option (b) SPIRE controller manager, `ClusterSPIFFEID`

The team installs `spire-controller-manager`. It creates entries from a `ClusterSPIFFEID` resource and the pod labels. Labels must be set only by the executor (the admission of pod labels is a control; see "not verified").

**YAML** (team repo, design):

```yaml
apiVersion: spire.spiffe.io/v1alpha1
kind: ClusterSPIFFEID
metadata:
  name: zero-workspaces
spec:
  spiffeIDTemplate: "spiffe://team.example/zero/ws/{{ .PodMeta.Labels[\"zero/ws\"] }}/sb/{{ .PodMeta.Labels[\"zero/sb\"] }}"
  podSelector:
    matchLabels:
      openshell.ai/managed-by: openshell
  namespaceSelector:
    matchLabels:
      kubernetes.io/metadata.name: zero-ws
  workloadSelectorTemplates:
    - "k8s:ns:zero-ws"
    - "k8s:sa:{{ .PodSpec.ServiceAccountName }}"
```

What SPIRE does (design): the controller creates an entry per matching pod; the parent is the node of the pod. The `zero/ws` label is the only input that decides the workspace; the executor sets it. Open: can a user set labels on a pod it controls directly (not verified); if yes, a user could name another workspace, so the admission control (e.g. a policy that refuses `zero/ws` labels outside the executor's service account) is required before option (b) ships.

**Who decides**: the executor (creates pods) and the cluster admin (installs the controller and admission policy). Neither is the user.

### C4. Pause and remove (mode C)

**CLI**

```sh
zero pause dev --executor https://executor.team.example
zero rm dev --executor https://executor.team.example
```

What happens (design): the executor deletes the pod. With option (a) the registration service deletes the entry; with option (b) the controller deletes the entry when the pod is gone. Token dies in ≤ 60 s (Z-INV-6).

---

## Not verified

These points are not settled. Each is open until a PoC or a source says otherwise.

1. **Podman/Docker workload attestor selector with OpenShell.** PoC 40 (`pocs/40-local-workload-identity/README.md`, Docker section) used `docker:label:openshell.ai/managed-by:openshell` and `docker:label:openshell.ai/sandbox-id:<id>` on the Docker driver (`run-docker.sh`, `run-host.sh`). The podman driver (`run.sh`) used `docker:label:openshell.managed:true`. The examples above use the Docker selectors. The podman selector for mode B on a podman host is not verified against the current OpenShell release.
2. **Entry pinning across agent cert renewal.** Design says the node ID stays the same if the key is kept. Not tested. If the node ID changes, every entry under the old `parentID` must be re-created.
3. **Can users set pod labels in option (b).** The `zero/ws` label decides the workspace. Not tested on a cluster. Needs an admission control (C3b) before option (b) can be used.
4. **Pocket ID device-code support.** The device-code login in B1 assumes Pocket ID supports the device authorization grant. Not verified.
5. **Workspace ID uniqueness across users (ADR 0077).** ADR 0077 gives `z-` + 12 hex from `crypto/rand`. The uniqueness across all users of one team server is assumed from the random space, not tested, and the registration service does not check it on create.

---

## Errors

One line each. The fix names the command or file.

| error (message as designed) | cause | fix |
|---|---|---|
| `setup: /etc/zero/setup.yaml not owned by root` | file owner is not root | `sudo chown root:root /etc/zero/setup.yaml`, and `chmod 0644` |
| `identity: agent cert expired` | 30-day cert not renewed | `sudo zero install --join https://zero.team.example/enrol` |
| `identity: login required` | enrolment login expired | `sudo zero install --join https://zero.team.example/enrol` |
| `registration: workspace not owned by caller` | `team.yaml` has another owner | ask the admin: `zero team workspace add --id ... --owner bob` (MR) |
| `registration: parent is not your node` | request used another node | zero bug; re-run `zero up dev`; file an issue |
| `entry: registered=false` | wrong selector for the driver | use `docker:label:openshell.ai/...` on Docker, `openshell.managed:true` on podman (PoC 40) |
| `warden: audience mismatch` | token `aud` is not `warden` | zero-cp must request `aud=warden` for Warden; check the mount's `bound_audiences` |
| `warden: issuer mismatch` | `bound_issuer` differs from `jwt_issuer` | set `bound_issuer` to `https://oidc-discovery.team.example` (team repo) |
| `warden: subject not bound to role` | sub has another workspace ID | the sandbox is in the wrong workspace; `zero rm` and `zero up` again |
| `spire: node evicted` | user left, or cert revoked | expected after `zero team user remove`; re-enrol with `sudo zero install --join` if still a member |
| `k8s_psat: cluster not trusted` | cluster `prod` missing in SPIRE server values | add the cluster under `nodeAttestor.k8s_psat.clusters` (team repo) |
| `executor: pod label zero/ws not set` | executor did not set the label | fix the executor; option (b) needs it |
| `doctor: identity external unreachable` | `address` or bundle wrong | check `identity.external.address` and `bundle` in `/etc/zero/setup.yaml` |

---

## Work packages

Bottom-up order. Each package fits one PR. "Parallel" marks packages that can start when their dependencies are done and do not touch the same files. Links are to issues; each open issue links PR #353.

| WP | title | modes | depends on | size | parallel | issue |
|---|---|---|---|---|---|---|
| WP1 | SPIFFE ID scheme `zero/ws/<w>/sb/<s>`, breaking, no alias | A | none | S | no (first) | [#356](https://github.com/Breee/z3r0/issues/356) |
| WP2 | `/etc/zero/setup.yaml` `identity.external` loader and owner check | B | WP1 | M | yes, with WP7 | [#223](https://github.com/Breee/z3r0/issues/223) |
| WP3 | `sudo zero install --join` without login: admin-placed cert, `sudo zero install` from YAML | B | WP2 | M | no | [#357](https://github.com/Breee/z3r0/issues/357) |
| WP4 | Registration service: entries for the caller's workspaces only, `parentID` = caller node | B, C | WP2, WP5 (node record), WP9 (membership) | L | yes, with WP6 | [#358](https://github.com/Breee/z3r0/issues/358) |
| WP5 | Enrolment with device-code login, 30-day agent cert, node record per user | B | WP2, WP3 | L | no | [#355](https://github.com/Breee/z3r0/issues/355) |
| WP6 | Warden `jwt` mount per issuer and role per workspace on the stack | B, C | WP4 | M | yes, with WP4 | [#340](https://github.com/Breee/z3r0/issues/340) |
| WP7 | `zero doctor` and `zero ls` identity lines (mode, attestor, cert expiry) | A, B | WP1, WP2 | S | yes, with WP2 | [#359](https://github.com/Breee/z3r0/issues/359) |
| WP8 | Mode C research PoC: k8s_psat, ClusterSPIFFEID vs registration service | C | WP4 (interface) | L | yes, after WP4 interface is fixed | [#354](https://github.com/Breee/z3r0/issues/354) |
| WP9 | `zero team` admin commands and `team.yaml` (identity, credentials, membership) | B, C | #338 | M | yes, with WP1 | [#360](https://github.com/Breee/z3r0/issues/360) |

### WP1. SPIFFE ID scheme (mode A)

* **Scope**: `internal/zero/identity.go` (`identityID`, orphan sweep of `openshell/sandbox/`), `internal/zero/token.go` (`tokenSandbox` accepts only the new prefix), unit tests. PoCs 08–44 keep old IDs.
* **DONE**: `identityID` emits only the new prefix; `tokenSandbox` refuses the old one (test); `sudo zero install --identity` removes old entries and reports the count; a rename keeps the ID (test).
* **PROOF**: local machine, mode A: `sudo zero install --identity`, `zero up dev`, `spire-server entry show` lists `spiffe://openshell.local/zero/ws/z-…/sb/…`; `zero pause dev`.

### WP2. setup.yaml identity.external (mode B)

* **Scope**: setup loader (`/etc/zero/setup.yaml`, ADR 0073), `identity.external` keys (`address`, `trust_domain`, `bundle`, `agent_cert`, `agent_key`, `enrol`); refuse a file not owned by root or writable by group/others; no secret contents in the file.
* **DONE**: loader test for each key; refusal test for owner and mode; the YAML from the ADR example parses to the same struct as the CLI writes.
* **PROOF**: stack VM (`spire.localhost`): write the YAML by hand, `sudo zero doctor` shows the external block; `chown` the file to a user, `sudo zero install` refuses.

### WP3. install --join without login (mode B)

* **Scope**: `sudo zero install --join <enrol URL> --cert <file> --key <file>` writes the cert and key under `/etc/zero/identity/` (key 0600) and the keys of WP2. Without `--cert`, `--join` needs WP5; `sudo zero install` alone applies a hand-written YAML.
* **DONE**: placed files and hand-written YAML give the same `identity.external` keys (test); the agent attests with the placed cert (x509pop).
* **PROOF**: stack VM: admin places `agent.pem`/`agent.key` (MDM-style), `sudo zero install`; `zero doctor` shows x509pop and the external address.

### WP4. Registration service (modes B and C)

* **Scope**: service that creates and deletes SPIRE entries; membership check against `team.yaml` (ADR 0089) on every call; `parentID` is the caller's node (from the node record), never a request field; SPIFFE prefix `spiffe://<td>/zero/ws/<w>/` for the caller's workspaces only; refusals logged; delete on `zero pause`/`rm`; delete of all entries when a user is removed (B6).
* **DONE**: caller not owning `w` gets refused and logged (test); `parentID` equals the caller's node (test); pause/rm delete the entry; removed user's entries deleted (test).
* **PROOF**: stack: as bob `zero up dev` creates the entry; as carol `zero up` on bob's `z-…` is refused; `zero pause dev` removes the entry (`spire-server entry show`).

### WP5. Enrolment with device-code login (mode B)

* **Scope**: `sudo zero install --join` with the device-code login (Pocket ID, device-code support not verified); agent key created on the host; CSR; enrolment service signs a 30-day cert for the login's `sub`; node record owned by that user; renewal before expiry.
* **DONE**: a second user cannot reuse a node record (test); renewal keeps the node ID if the key is kept (test, see not verified 2); expiry shown by WP7.
* **PROOF**: stack, two VMs: bob and carol enrol; carol's cert on bob's node is refused; `sudo zero install --join` again renews bob's cert.

### WP6. Warden jwt mount and role per workspace (modes B, C)

* **Scope**: team repo Warden config: `auth "jwt" "team"` with `jwks_url`, `oidc_discovery_url`, `bound_issuer` = real `jwt_issuer`, `bound_audiences = ["warden"]`; one role per workspace `z-<w>` with `bound_subject` `spiffe://<td>/zero/ws/<w>/sb/*` and the workspace policy (ADR 0082). Field names verified in this package (rollout step 2), not assumed.
* **DONE**: token with the right audience accepted; wrong audience refused; wrong `bound_issuer` refused; another workspace's sub refused (all tests on the stack).
* **PROOF**: stack (`oidc-discovery.stack.localhost`): PoC script under `pocs/` with a README listing each check; output in the PR.

### WP7. zero doctor and zero ls identity lines (modes A, B)

* **Scope**: `zero doctor` prints mode, node attestor, trust domain, external address, agent cert expiry (warn < 3 days), consumers reading the local bundle; `zero ls` prints entry count and orphans. Files: doctor and ls commands, identity status reader in `internal/zero/identity.go`.
* **DONE**: each mode prints its lines (unit tests for A, B, expired cert); `zero ls` lists orphans.
* **PROOF**: local machine (mode A) and stack VM (mode B): `zero doctor`, `zero ls` output in the PR.

### WP8. Mode C research PoC (k8s_psat, ClusterSPIFFEID vs registration service)

* **Scope**: kind stack in `pocs/`: SPIRE agent DaemonSet with `k8s_psat` on cluster `prod`; executor pod creates a sandbox pod with `zero/ws` and `zero/sb` labels; compare (a) registration service (WP4) and (b) `ClusterSPIFFEID`; answer the questions in #354 (admin rights, per-user limit, lifecycle, executor fit). Also check the k8s workload selector and whether a user can set pod labels (not verified 1 and 3).
* **DONE**: comparison table with sources; PoC README lists each check; ADR 0093 section 3 updated with the choice (follow-up ADR).
* **PROOF**: kind stack: the scripted run; `spire-server entry show` for both options; a user-created pod with `zero/ws` label tested against admission.

### WP9. zero team admin commands and team.yaml (modes B, C)

* **Scope**: `zero team identity set`, `zero team workspace add|remove`, `zero team user remove`; `team.yaml` keys `identity.{trust_domain,enrol,registration}`, `credentials.warden`, `workspaces[].{id,name,owner}`; each change is an MR (ADR 0089), comments kept (ADR 0074 rule 2).
* **DONE**: each command edits `team.yaml` and gives a reviewable diff, never applies directly; CLI output equals hand-written YAML (test); `user remove` triggers WP4 cleanup.
* **PROOF**: local git repo, then stack GitLab: run each command, `git diff` in the PR; WP4 cleanup check on the stack.

### Not in these packages

Federation (ADR 0093 §6) and the k8s_psat amendment to ADR 0073 (rollout step 4, after WP8) are not work packages yet.
