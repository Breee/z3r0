# PoC 40 — workload identity in the local version (#196)

## Question

Can every sandbox on one machine have an attested, short-lived identity that
survives (no join token), and can that identity carry the two things we want it
for: credentials granted per request, and commits that name the sandbox they
come from?

## Setup (all made by `run.sh`, removed at the end)

| Part | What |
|---|---|
| local CA + agent certificate | openssl; stand-in for what `zero install` would make |
| SPIRE server 1.12.4 | node attestor `x509pop` (CA bundle), agent SVID lifetime 120 s, JWT-SVID 5 min |
| SPIRE agent 1.12.4 | `x509pop` with the certificate, disk key manager, server bundle as trust bundle (no insecure bootstrap), docker workload attestor on the podman socket |
| OpenShell gateway 0.1.8 and 0.1.10 | throwaway container, `provider_spiffe_workload_api_socket` set |
| zero-cp stand-in | `pocs/09-zero-cp/zero-cp`: token endpoint, decision log, `POST /sign` with a per-session SSH key |
| sandboxes `id-a`, `id-b` | one SPIRE entry each, made and removed by the script (JWT lifetime 60 s) |

Chain: supervisor gets the JWT-SVID `spiffe://openshell.local/openshell/sandbox/<id>`
→ presents it to zero-cp as client assertion → zero-cp grants a token →
supervisor puts the token into the agent's request. The agent holds nothing.

## Result: 27 PASS, 0 FAIL

| Check | Result |
|---|---|
| agent attests with its certificate, no join token | yes |
| sandbox without an entry gets no identity, request fails closed (502) | yes |
| sandbox a and b: token granted; zero-cp log names each SPIFFE ID | yes |
| agent process sees neither the token nor the identity socket | yes |
| agent SVID renewed after its lifetime, agent keeps running, token still granted | yes |
| agent container restarted: token still granted | yes |
| agent data lost: attests again with the same certificate, same id | yes |
| certificate from another CA: attestation refused | yes |
| entry of a removed: fails closed after the JWT lifetime; b not affected | yes |
| commit made in the sandbox, signed through zero-cp; git verifies it with the session key | yes |
| commit signed with a key the agent made itself: git refuses, GitLab says `unknown_key` | yes |
| zero-cp log: payload hash of the commit + SPIFFE ID of the sandbox | yes |
| `/sign` without a granted token: 401 | yes |
| signing key in no file and no environment of the sandbox | yes |
| GitLab shows the commit as `verified`; still `verified` after the session key is deleted | yes |

## Findings

- The join token of the upstream demo is one-time; that is why its agent stopped
  after about two hours (MG11). `x509pop` + disk key manager renews and
  re-attests.
- zero has to make and remove one SPIRE entry per sandbox itself; OpenShell
  0.1.10 does that only for Kubernetes.
- The upstream demo scripts still need the C49 changes on 0.1.10. zero needs
  only the gateway setting and the provider profile, not the demo.
- Commit signing on gitlab.com has to be SSH: X.509 signatures get no Verified
  badge on GitLab.com (self-managed only). The session key is added to the
  human's account (`usage_type: signing`, title names the SPIFFE ID). Deleting
  the key keeps old commits Verified; revoking it marks them Unverified.
- The private signing key stays with zero-cp. In the sandbox `gpg.ssh.program`
  is a script that sends the payload to zero-cp; the supervisor adds the
  granted token.
- Credentials per request from the identity (tool token, cluster token) were
  shown before: PoC 09, 13, 14, 15. Not run again here.

## Docker (`run-docker.sh`): 9 PASS, 0 FAIL

Rootless Docker, OpenShell 0.1.10 gateway as a host process with `compute_driver = "docker"` and `provider_spiffe_workload_api_socket`; SPIRE server and agent as containers of the same Docker daemon.

- Agent attests with its certificate; sandbox without an entry fails closed; sandboxes a and b get a token, zero-cp names each by its SPIFFE ID; the agent sees neither token nor socket; entry removed ends access, the other sandbox is not affected.
- The Docker driver labels its containers differently from the podman driver. The entry selectors are `docker:label:openshell.ai/managed-by:openshell` and `docker:label:openshell.ai/sandbox-id:<id>` (podman: `openshell.managed:true`). With the podman selector the agent answers `No identity issued ... registered=false`.

## Host processes (`run-host.sh`): 12 PASS, 0 FAIL

The layout zero can install: no SPIRE container. Server and agent are the
release binaries (SPIRE 1.12.4, `spire-1.12.4-linux-amd64-musl.tar.gz`,
sha256 `fb1f04c7dd82422e1d8cc55e2dedff65eda3d1f1fb40a787c5b1b6309d46436f`)
run as host processes of one user; gateway as host process, rootless Docker,
OpenShell 0.1.10.

- Two local CAs are made before anything runs: the trust root (the server
  signs under it, `UpstreamAuthority "disk"`) and the CA of the node
  certificate (`x509pop`). The agent gets the root as `trust_bundle_path`, so
  it needs nothing from a running server.
- The agent starts before the server (it retries bootstrap by itself; SPIRE 1.17 rejects `retry_bootstrap`) and attests
  once the server is up. After both are stopped and started again, agent
  first, a sandbox still gets its token.
- The agent as a plain process of the user who owns the Docker socket attests
  the supervisor (no `--pid=host` container needed).
- Same checks as the Docker run: no entry fails closed, grant per sandbox,
  agent in the sandbox sees neither token nor socket, entry removed ends
  access.

Not shown: server and agent under two different users (server with the login
user, agent with the system user); that is only the file ownership of the
CA files and is proven at the install.

## Limits

- Run on 0.1.8 (default) and on 0.1.10 (CLI 0.1.10, gateway and supervisor
  from `quay.io/ai-openshell` by digest): 27 PASS each, no change to the files.
  The 0.1.10 images carry no signature (`cosign tree`), so only a digest pin
  is possible for them.
- `run.sh` is podman. The Docker variant (`run-docker.sh`) covers attestation, entries, token grant and removal; it does not repeat renewal, restart and commit signing.
- Whoever owns the podman socket can start a container with a sandbox's labels
  and get its identity (PoC 08). The identity is as strong as the socket owner.
- CA key, agent key and signing key are plain files in the work dir.
- Removal takes effect after the JWT-SVID lifetime (60 s here).
- Commits appear under the human's account and e-mail; the sandbox is named by
  the key title and zero-cp's log, not by GitLab.
- Which fine-grained token permission may add a signing key: not read.
- The signing script in the sandbox is plain shell; the agent can ask zero-cp to
  sign any payload of its own session. It cannot sign as another session.

## Run

```
SIGN_PROJECT=<gitlab project path> pocs/40-local-workload-identity/run.sh
```

About 6.5 minutes. Without `SIGN_PROJECT` the GitLab checks are skipped.
Needs podman, openshell 0.1.8 CLI, glab login, go, openssl. For 0.1.10 set
`OPENSHELL`, `GATEWAY_IMAGE`, `SUPERVISOR_IMAGE`.

Docker: `pocs/40-local-workload-identity/run-docker.sh` (about 3 minutes).
