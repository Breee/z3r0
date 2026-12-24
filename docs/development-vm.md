# Disposable development VM

Prefer a disposable VM for development, installation and tests that may change the host. KubeVirt is the current implementation. It is developer tooling, not a zero sandbox backend or a `zero install` dependency.

## Requirements

- Linux host with KVM, `git`, `kubectl`, `ssh`, and [yq](https://github.com/mikefarah/yq/).
- A KubeVirt cluster and its kubectl context (default `kind-stack`).
- `virtctl`: `kubectl krew install virt`.
- For the local cluster, see [Breee/stack](https://github.com/Breee/stack) and its `README.md` Disposable VMs section. It deploys KubeVirt with Argo CD and owns `scripts/vm`.

## Create, use, delete

From the zero checkout:

```bash
scripts/dev-vm create zero-dev
scripts/dev-vm copy zero-dev
scripts/dev-vm ssh zero-dev
# Inside the VM: the tracked tree plus uncommitted, non-ignored changes:
cd /home/ubuntu/zero-src
make test

scripts/dev-vm list
scripts/dev-vm console zero-dev
scripts/dev-vm delete zero-dev
```

The default is Ubuntu 24.04 with 2 CPUs, 4 GiB RAM and 20 GiB scratch space. Set `VM_CPUS`, `VM_MEMORY`, or `VM_DISK` before `create` to increase them. `KUBECTL_CONTEXT` selects another KubeVirt cluster.

The first run clones `Breee/stack` into `~/.local/state/zero/dev-vm/stack`; `ZERO_DEV_VM_STACK` selects an existing checkout and `ZERO_DEV_VM_UPDATE=1` fast-forwards a clean one. The VM implementation is not duplicated here. Generated manifests, SSH keys, and the source archive stay outside git. `create` and `copy` copy tracked files plus uncommitted, non-ignored changes; ignored files are not copied. Never put credentials in tracked or non-ignored source paths. Use `copy NAME` to refresh an existing VM.

Each VM has a dedicated SSH key and no password login. SSH goes through the Kubernetes API; no public port or ingress is created. Root and scratch disks are ephemeral: **deleting the VM deletes its packages, files, disks and key**. Keep work elsewhere and delete the VM when finished.

Nested MicroVM tests require `/dev/kvm` inside the guest; this is not currently provided. Do not claim `zero up --sandbox-backend vm` proof without it. Ordinary rootless Podman sandboxes work.

## Recreate the cluster

A recreated kind cluster contains no old VMs. Recreate development VMs instead of trying to reuse their disks or SSH keys.

For a new local cluster, use an existing `Breee/stack` checkout with its machine-local prerequisites already configured:

```bash
cd /path/to/stack
make setup
kubectl --context kind-stack -n argocd wait application/kubevirt --for=jsonpath='{.status.sync.status}'=Synced --timeout=10m
kubectl --context kind-stack -n kubevirt wait kubevirt/kubevirt --for=condition=Available --timeout=10m
cd /path/to/z3r0
ZERO_DEV_VM_STACK=/path/to/stack scripts/dev-vm create zero-dev
```

`make setup` follows stack's prerequisites, creates the cluster if absent, and restores Argo CD. Argo CD then installs KubeVirt from the pinned stack manifests. It may use existing machine-local secrets and request interactive identity setup; it does not copy them into zero or its VMs. For a fresh machine, follow stack's README first. The script requires an existing KubeVirt cluster and does not create one silently.

After cluster recreation, the wrapper's cloned stack under `~/.local/state/zero/dev-vm` can remain. Old VM directories under `~/.local/state/zero/dev-vm/stack/vms` contain obsolete keys. Confirm the VM is absent before removing one:

```bash
kubectl --context kind-stack -n vms get vm zero-dev
# Expected after cluster recreation: NotFound
rm -rf ~/.local/state/zero/dev-vm/stack/vms/zero-dev
scripts/dev-vm create zero-dev
```

Never remove local state for a VM that still exists; use `scripts/dev-vm delete NAME` instead.
