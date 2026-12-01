---
status: accepted
date: 2026-11-30
deciders: bree
requirements: [Z-INV-1, Z-INV-2, Z-INV-4, Z-INV-6]
---

# 0070 — With the identity part on, git fetch and push go through the gate, which holds the forge token

## Context

With the identity part on (ADR 0068), credentials should be granted per request to the sandbox's identity instead of being stored in OpenShell.

PoC 43 showed where that stops for the forge:

- Forge API calls work with a granted token (`Authorization: Bearer`).
- Git over HTTPS on gitlab.com accepts only `Authorization: Basic`. An OpenShell 0.1.10 token grant can place a value only as `Bearer` or as a raw header value without a space. So git cannot use a grant (caveat C66, upstream draft, #198).

Today the push gate in zero-cp is a proxy. The sandbox's git sends a placeholder, OpenShell swaps in the stored forge token, and the gate passes it on. zero-cp itself does not hold the token. Fetch goes straight to the forge with the same stored token. The gate knows the sandbox by a key in the URL.

PoC 44 showed the other way (26 checks pass, podman and rootless Docker): a gate that holds the forge token serves clone, fetch and push; the sandbox holds no forge credential; the gate knows the sandbox by a token granted to its identity; a repo outside the workspace, a path that is not a git operation, and a caller without identity are refused; removing the SPIRE entry ends access.

## Decision

With the identity part on:

1. zero keeps the forge token of a sandbox in its own state (file readable by the login user only). OpenShell stores no forge credential for git.
2. The gate in zero-cp serves fetch and push for the repos of the workspace: `info/refs` for `git-upload-pack` and `git-receive-pack`, `git-upload-pack`, `git-receive-pack`. Everything else is refused. The gate adds the forge token itself toward the forge.
3. The git remote in the sandbox points at the gate for fetch and push.
4. The gate knows the sandbox by a token that zero-cp grants to the sandbox's identity (OpenShell token grant on the gate address). The key in the URL is no longer what names the sandbox.
5. The token endpoint of zero-cp tells its consumers apart (model proxy key, gate), so a grant for one cannot be used for the other.
6. The push rules stay as they are: session branch only, no delete, size limits, pipeline rules (ADR 0044).
7. Forge API calls from the sandbox (glab, tools) get a `Bearer` token from the grant (PoC 43). If that cannot be built, the reason is recorded as a caveat and the API credential stays stored.

With the identity part off nothing changes: stored forge credential held by OpenShell, fetch straight to the forge, push through the gate, key in the URL.

When OpenShell can place `Basic` from a grant (#198), fetch may go straight to the forge again. That would be a new decision.

## Consequences

- No forge credential for git in the sandbox or in OpenShell's store. It lives in zero's state, like the model proxy key.
- Every fetch is now recorded by the gate with the sandbox's identity, as pushes already are.
- zero-cp is on the path of every fetch. When it is down, fetch and push fail closed.
- All git traffic of a sandbox goes through one process of the login user. Large clones take its time and memory.
- The token granted for the gate is a bearer value on the host's loopback between supervisor and zero-cp. The agent does not see it.
- Git LFS is not covered. Not shown in PoC 44.
- Built in #199: sandboxes of a container runtime; sandboxes in a VM keep the stored credential.
