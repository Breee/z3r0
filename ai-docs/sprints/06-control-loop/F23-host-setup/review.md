# F23 — Review

## Step 1: Fresh-host prerequisites and package layout

```sh
stat -c '%A %a %U:%G %n' /usr/local/bin/newuidmap /usr/local/bin/newgidmap
podman info --format 'rootless={{.Host.Security.Rootless}} networkBackend={{.Host.NetworkBackend}}'
test -r /etc/containers/policy.json && echo 'policy.json: present'
gh release view v0.1.13 -R ai-openshell/openshell --json body --jq .body
dpkg-deb -I /tmp/opencode/openshell-deb/openshell_amd64.deb control
```

Expected: uid/gid mappers are root-owned mode 4755; rootless podman uses netavark; the policy exists. OpenShell 0.1.13 names the package/driver move. The inspected official package describes `openshelld` with integrated Docker, Podman and VM drivers. The local package evidence and limitations are in `ai-docs/upstream/uniget-openshell-drivers.md`; its temporary paths are not installation instructions.
