# Read-only GitLab and Kubernetes MCP through zero's relay

What this shows, and what was run. Verified on 2026-12-30 in a test VM (z207, zero from merged main ef66fd9) against a local kind GitLab 19.7 and a Kubernetes API. Model side: not verified through zero (see the last section).

## 1. GitLab: the token in your own file

The token never goes in the team config. Put the command that prints it in your local file (`~/.local/state/zero/local.yaml`). Run on z207 with merged main (ef66fd9), these commands printed the lines shown:

```sh
zero config set --global mcp_tokens.gitlab "pass show GITLAB_MCP_TOKEN"
zero config list --global
```

Expected output (the command is never shown):

```
mcp_tokens.gitlab  set
```

The token needs the `mcp` scope (GitLab answers `403 insufficient_scope` without it) and `read_api`. Verified on z207: a token with `read_api read_user` alone got `403 insufficient_scope`; adding `mcp` fixed it. Mint it in GitLab under Settings > Access tokens, with a short expiry.

## 2. Grant the server and one read tool

In `~/.config/zero/config.yaml`, in the workspace's `policy:`:

```yaml
workspaces:
  app:
    policy:
      mcp_servers:
        - name: gitlab
          url: https://gitlab.example.com/api/v4/mcp
          token_env: GITLAB_MCP_TOKEN   # used only if mcp_tokens.gitlab is not set
          tools:
            - get_project
```

`token_env` is still required by the config. The relay uses `mcp_tokens.gitlab` when it is set and falls back to the variable named by `token_env` otherwise (`internal/zero/mcprelay.go`, `mcpToken`). Verified on z207: the relay call succeeded with `mcp_tokens.gitlab` set.

`zero up` asks before it grants a new server; `zero up --approve` answers yes.

## 3. Check the relay from inside the sandbox

The sandbox calls the relay; the token stays on your machine. The verified calls were `initialize` then `tools/call`:

```
initialize via relay:  HTTP/1.1 200 OK   (serverInfo: Official GitLab MCP Server 19.7.0)
tools/call get_project (root/ws-a-proj): 200, id 33, default_branch main, visibility private
```

An ungranted tool or server returns HTTP 403 `tool not granted to this workspace` (see `docs/content/docs/policy.md`).

## 4. Kubernetes (relay)

Kubernetes MCP is granted the same way, with an `https` URL and a read-only tool list (the server itself must be read-only; see ADR 0098):

```yaml
      mcp_servers:
        - name: kube-readonly
          url: https://kube-mcp.example.internal:18443/mcp
          token_env: KUBE_MCP_TOKEN
          tools:
            - pods_list_in_namespace
            - pods_get
```

Status: the relay path for an `https` server is checked in the policy page (kubernetes-mcp-server over TLS, from inside a sandbox). It was not re-run for this write-up on z207; the GitLab run above is the one reproduced here.

## 5. Private CA (a self-hosted GitLab or MCP server behind your own CA)

The relay trusts the system CA store on the machine where zero runs, not a zero setting. Install your CA there first, then restart the service:

```sh
# Debian/Ubuntu
sudo install -m644 your-ca.crt /usr/local/share/ca-certificates/your-ca.crt
sudo update-ca-certificates
systemctl --user restart zero-cp
```

Verified on z207: with the mkcert root installed in the system store, `curl https://gitlab.localhost/api/v4/version` verified without `-k`, and the relay reached GitLab. Without it the relay fails the TLS check and the call does not go through.

## Model side (not verified)

Asked: a tool-calling model through zero's normal path (a LiteLLM you run, added as `endpoints:` with `provider_keys`, so `zero up` builds the model config). Result on z207:

- The kind LiteLLM (`https://litellm.localhost`) answers and `ollama/llama3.2:3b` returns a real `get_project` tool call (checked directly against the LiteLLM API).
- zero's model proxy did not start on that VM: it needs Docker, and the proxy image's layers need more free root disk than the test VM has (2.4 GB root, full at the LiteLLM pull). This is a finding, not a fix; the proxy runs on a machine with enough space.
- Because the proxy did not start, opencode in the sandbox did not call `get_project` through zero's model path. Not verified.

## 6. Kubernetes on this machine, read-only (setup, ADR 0101)

This is the Kubernetes path on one machine. The server runs on the host (never in the sandbox), read-only, on loopback. zero's relay calls it over `http://127.0.0.1` (allowed only for loopback, ADR 0101). No TLS front, no tunnel, no server flag that turns off a check.

1. **Identity: a ServiceAccount bound to `view`, in one namespace.** The namespace is yours; use a placeholder.

   ```sh
   kubectl --context <context> create namespace <ns>
   kubectl --context <context> -n <ns> create serviceaccount mcp-reader
   kubectl --context <context> -n <ns> create rolebinding mcp-reader-view \
     --clusterrole=view --serviceaccount=<ns>:mcp-reader
   kubectl --context <context> auth can-i get secrets -n <ns> --as=system:serviceaccount:<ns>:mcp-reader   # expect: no
   ```

2. **A short-lived token, in a 600 file the server's kubeconfig reads.** Never print it.

   ```sh
   umask 077; mkdir -p ~/.local/state/zero/mcp-kube
   kubectl --context <context> -n <ns> create token mcp-reader --duration=1h > ~/.local/state/zero/mcp-kube/token
   ```

   Keep the kubeconfig (same cluster server and CA, that token) in the same directory, mode 600.

3. **The read-only server, on loopback.** `config.toml`:

   ```toml
   port = "18093"
   bind_address = "127.0.0.1"
   read_only = true
   disable_destructive = true
   toolsets = ["core"]

   [[denied_resources]]
   group = ""
   version = "v1"
   kind = "Secret"
   ```

   ```sh
   KUBECONFIG=~/.local/state/zero/mcp-kube/kubeconfig kubernetes-mcp-server --config config.toml
   ```

   Check it listens on `127.0.0.1:18093` only (`ss -ltn`).

4. **The token for zero, by command (never in the team config).**

   ```sh
   zero config set --global mcp_tokens.kube-readonly "cat $HOME/.local/state/zero/mcp-kube/token"
   ```

   The relay reads the token at each call, so a rotated token needs no restart.

5. **Grant the read tools in the workspace policy.** Only read tools; the list is explicit.

   ```yaml
   policy:
     mcp_servers:
       - name: kube-readonly
         url: http://127.0.0.1:18093/mcp
         token_env: KUBE_MCP_TOKEN   # used only if mcp_tokens.kube-readonly is not set
         tools:
           - pods_get
           - pods_list_in_namespace
   ```

   `zero up --approve` accepts the new grant (a new server asks first; see section 2).

6. **Check from inside the sandbox.** The relay URL is in the sandbox's opencode config; initialize, then call a tool. A write tool or a Secret read is refused (`tool not granted`, or the server's own refusal).

Restart `zero-cp` after installing a new zero build (`systemctl --user restart zero-cp`), or the relay keeps the old check.

### Not done here: LiteLLM as the upstream

The cluster LiteLLM (https) can front the same server through its MCP gateway, with `allow_all_keys: false` and a per-key grant (PoC 57). That changes a shared gateway's config, so it is not part of this setup. It is a follow-up with its own decision.
