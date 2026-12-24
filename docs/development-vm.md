# Disposable development VM

Prefer a disposable VM for development, installation and tests that may change the host. KubeVirt is the current implementation. It is developer tooling, not a zero sandbox backend or a `zero install` dependency.

## Requirements

- Linux host with KVM, `git`, `kubectl`, `ssh`, and [yq](https://github.com/mikefarah/yq/).
- A KubeVirt cluster and its kubectl context `<kube-context>`, the name of your kubeconfig context for that cluster. `scripts/dev-vm` uses the `KUBECTL_CONTEXT` default set in its script; set `KUBECTL_CONTEXT` to override.
- `virtctl`: `kubectl krew install virt`.
- For the local cluster, see the stack repository (`<stack-repo>`) and its `README.md` Disposable VMs section. It deploys KubeVirt with Argo CD and owns `scripts/vm`.

## Create, use, delete

`<vm-name>` is a name you choose for the VM (no default; `scripts/dev-vm` requires it). Quote it or substitute it, since an unquoted `<` is a shell redirect.

From the zero checkout:

```bash
scripts/dev-vm create "<vm-name>"
scripts/dev-vm copy "<vm-name>"
scripts/dev-vm ssh "<vm-name>"
# Inside the VM: the tracked tree plus uncommitted, non-ignored changes:
cd /home/ubuntu/zero-src
make test

scripts/dev-vm list
scripts/dev-vm console "<vm-name>"
scripts/dev-vm delete "<vm-name>"
```

The default is Ubuntu 24.04 with 2 CPUs, 4 GiB RAM and 20 GiB scratch space. Set `VM_CPUS`, `VM_MEMORY`, or `VM_DISK` before `create` to increase them. `KUBECTL_CONTEXT` selects another KubeVirt cluster.

The first run clones `ZERO_DEV_VM_STACK_REPO` (set it to the stack clone URL) into `~/.local/state/zero/dev-vm/stack`; `ZERO_DEV_VM_STACK` selects an existing checkout and `ZERO_DEV_VM_UPDATE=1` fast-forwards a clean one. The VM implementation is not duplicated here. Generated manifests, SSH keys, and the source archive stay outside git. `create` and `copy` copy tracked files plus uncommitted, non-ignored changes; ignored files are not copied. Never put credentials in tracked or non-ignored source paths. Use `copy NAME` to refresh an existing VM.

Each VM has a dedicated SSH key and no password login. SSH goes through the Kubernetes API; no public port or ingress is created. Root and scratch disks are ephemeral: **deleting the VM deletes its packages, files, disks and key**. Keep work elsewhere and delete the VM when finished.

Nested MicroVM tests require `/dev/kvm` inside the guest; this is not currently provided. Do not claim `zero up --sandbox-backend vm` proof without it. Ordinary rootless Podman sandboxes work.

## Recreate the cluster

A recreated kind cluster contains no old VMs. Recreate development VMs instead of trying to reuse their disks or SSH keys.

For a new local cluster, use an existing stack checkout with its machine-local prerequisites already configured:

```bash
cd /path/to/stack
make setup
kubectl --context "<kube-context>" -n argocd wait application/kubevirt --for=jsonpath='{.status.sync.status}'=Synced --timeout=10m
kubectl --context "<kube-context>" -n kubevirt wait kubevirt/kubevirt --for=condition=Available --timeout=10m
cd /path/to/z3r0
ZERO_DEV_VM_STACK=/path/to/stack scripts/dev-vm create "<vm-name>"
```

`make setup` follows stack's prerequisites, creates the cluster if absent, and restores Argo CD. Argo CD then installs KubeVirt from the pinned stack manifests. It may use existing machine-local secrets and request interactive identity setup; it does not copy them into zero or its VMs. For a fresh machine, follow stack's README first. The script requires an existing KubeVirt cluster and does not create one silently.

After cluster recreation, the wrapper's cloned stack under `~/.local/state/zero/dev-vm` can remain. Old VM directories under `~/.local/state/zero/dev-vm/stack/vms` contain obsolete keys. Confirm the VM is absent before removing one:

```bash
kubectl --context "<kube-context>" -n vms get vm "<vm-name>"
# Expected after cluster recreation: NotFound
rm -rf ~/.local/state/zero/dev-vm/stack/vms/"<vm-name>"
scripts/dev-vm create "<vm-name>"
```

Never remove local state for a VM that still exists; use `scripts/dev-vm delete NAME` instead.
