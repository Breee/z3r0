---
title: Setup
weight: 25
description: "Install zero's dependencies in order, from any directory, with one command or by hand."
---

This page installs everything zero needs, in order. [Install](../install/) lists the tools and sign-ins; this page runs the steps.

## One command

From the checkout, as your normal user:

```sh
git clone https://github.com/Breee/z3r0 && cd z3r0
scripts/setup.sh
```

The script installs uniget's OpenShell and podman when they are missing, builds zero, copies it to `/usr/local/bin/zero`, and runs `sudo zero install`. It does not copy `zero-cp`; after it runs, add `sudo install -m 0755 bin/zero-cp /usr/local/bin/zero-cp` and then `sudo zero install --podman` again. It asks for your password for the install steps. Run it again any time; it installs only what is missing.

Check the result from any directory:

```sh
cd /tmp && zero doctor
```

## By hand

```sh
# 1. uniget: https://docs.uniget.dev
# 2. OpenShell (CLI, gateway and drivers)
sudo uniget install openshell
# 3. container tool
sudo uniget install podman uidmap passt
# 4. zero, then wire the host (zero-cp must sit next to zero)
make build && sudo install -m 0755 bin/zero bin/zero-cp /usr/local/bin/
sudo zero install --podman
zero doctor
```

zero needs OpenShell 0.1.12 or newer. `openshell --version` and `openshell-gateway --version` must print the same version.

## Custom paths: /etc/zero/setup.yaml

With no setup file, zero finds OpenShell on `PATH` and next to the gateway. Write `/etc/zero/setup.yaml` only for values that differ. The file is root-owned and holds paths and names, never secrets. The directory does not exist by default:

```sh
sudo install -d -m 0755 /etc/zero
```

Or let the script write it:

```sh
scripts/setup.sh --openshell-gateway /opt/openshell/bin/openshell-gateway \
  --openshell-driver-dir /opt/openshell/libexec/openshell
```

Written by hand, the file looks like this:

```yaml
# /etc/zero/setup.yaml
openshell:
  cli: /opt/openshell/bin/openshell
  gateway: /opt/openshell/bin/openshell-gateway
  driver_dir: /opt/openshell/libexec/openshell
```

Keys: `cli`, `gateway`, `driver_dir` under `openshell`. Each path must be owned by root, and its directories must not be writable by others. Otherwise `sudo zero install` refuses and names the fix. Then run `sudo zero install` again.

## External SPIRE server: /etc/zero/setup.yaml

For a SPIRE server you run yourself, add the `identity.external` block. zero then runs no SPIRE server and creates no local CAs; the agents join the server you name. Install with `sudo zero install --identity`:

```yaml
# /etc/zero/setup.yaml
identity:
  enabled: true
  spire_agent: /usr/local/bin/spire-agent
  external:
    address: spire.corp.example:8081
    trust_domain: corp.example
    bundle: /etc/zero/spire/bundle.crt
    agent_cert: /etc/zero/spire/agent.crt
    agent_key: /etc/zero/spire/agent.key
```

All five `external` keys are required. The files stay where they are; they must be root-owned, and the key must be 0600. See [Install](../install/#external-spire-server) for the details.

## Update OpenShell on a running host

uniget cannot replace a running driver. Stop zero's gateways first:

```sh
# for each workspace with a running sandbox:
zero -w NAME down
sudo uniget upgrade
sudo zero install
zero doctor
```

## Next

[Your own dev image](../custom-image/): build the sandbox image yourself and point zero at it.

[Getting started](../getting-started/): your first workspace (`zero -w NAME workspace create`, then `zero -w NAME up`).
