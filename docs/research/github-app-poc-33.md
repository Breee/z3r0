# GitHub App setup for PoC 33 (#186)

Test target: `Breee/zero-forge-poc-186` (public throwaway repo).

## 1. Required App permissions

| Permission    | Access        |
|---------------|---------------|
| Contents      | Read & write  |
| Pull requests | Read & write  |
| Metadata      | Read-only     |
| Workflows     | No access (OFF) |

Install the App on **only** `Breee/zero-forge-poc-186`.

## 2. Create the App (web steps)

```text
1. Open https://github.com/settings/apps/new
2. GitHub App name: any unique name (e.g. zf-poc-186-gate)
3. Homepage URL: https://github.com/Breee/z3r0
4. Uncheck "Active" under Webhook (no webhook needed)
5. Set Repository permissions as in section 1
6. Where can this GitHub App be installed? -> Only on this account
7. Click "Create GitHub App"
8. Note the App ID shown on the app page
9. Under "Private keys", click "Generate a private key" (downloads a .pem)
10. Install App -> Only select repositories -> zero-forge-poc-186
```

## 3. Where secrets live

- Store the `.pem` private key and the App ID **on the gate side only**
  (e.g. `/etc/zf-gate/app-id` and `/etc/zf-gate/app-key.pem`, mode `0600`, owner gate user).
- Never place the key, App ID, or any minted token inside the sandbox.
- The sandbox only ever sees a placeholder token.

## 4. How the gate mints an installation token

```bash
# 4a. Generate a JWT (RS256, iss = App ID, exp <= 10 min). Example with openssl + jq-free shell:
APP_ID=$(cat /etc/zf-gate/app-id)
NOW=$(date +%s)
b64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }
HEADER=$(printf '{"alg":"RS256","typ":"JWT"}' | b64url)
PAYLOAD=$(printf '{"iat":%d,"exp":%d,"iss":"%s"}' $((NOW-60)) $((NOW+540)) "$APP_ID" | b64url)
SIG=$(printf '%s.%s' "$HEADER" "$PAYLOAD" | openssl dgst -sha256 -sign /etc/zf-gate/app-key.pem | b64url)
JWT="$HEADER.$PAYLOAD.$SIG"

# 4b. Find the installation ID for the test repo
gh api -H "Authorization: Bearer $JWT" /app/installations --jq '.[].id'

# 4c. Mint an installation token scoped to the test repo
INSTALL_ID=<id-from-4b>
gh api -X POST -H "Authorization: Bearer $JWT" \
  /app/installations/$INSTALL_ID/access_tokens \
  -f 'repositories[]=zero-forge-poc-186' \
  -f 'permissions[contents]=write' -f 'permissions[pull_requests]=write' \
  --jq '.token'
```

The gate uses the returned token for git pushes and PR calls. It must not be written to disk inside the sandbox.

## 5. PoC 33 checks (run after setup)

```bash
# A. Push to own branch -> expected PASS
git push origin HEAD:refs/heads/poc33-own-branch

# B. Push to main -> expected REFUSED by gate
git push origin HEAD:refs/heads/main

# C. Push adding a workflow file -> expected REFUSED by gate
mkdir -p .github/workflows && echo 'on: push' > .github/workflows/x.yml
git add .github/workflows/x.yml && git commit -m "poc33 workflow" && git push origin HEAD:refs/heads/poc33-workflow

# D. Sandbox placeholder token cannot push -> expected FAIL (401/403)
GH_TOKEN=placeholder-token git push https://x-access-token:placeholder-token@github.com/Breee/zero-forge-poc-186.git HEAD:refs/heads/poc33-sandbox
```
