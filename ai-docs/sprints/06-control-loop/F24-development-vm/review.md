# F24 — Review

## Step 1: VM-first development workflow

```sh
bash -n scripts/dev-vm
shellcheck scripts/dev-vm
shfmt -d scripts/dev-vm
scripts/dev-vm create zero-doc-test
scripts/dev-vm ssh zero-doc-test 'test -x /home/ubuntu/zero-src/scripts/dev-vm && test -f /home/ubuntu/zero-src/docs/development-vm.md && test -f /home/ubuntu/zero-src/ai-docs/handover-2026-12-19.md'
scripts/dev-vm list
scripts/dev-vm delete zero-doc-test
kubectl --context kind-stack -n vms get vm,vmi,pod
```

Expected: checks print nothing; create waits for SSH and copies the current tree; remote files exist; list shows the running VM; delete succeeds; the final command prints `No resources found in vms namespace.`

Result: passed 2026-12-19. An ignored `bin/zero` existed on the host and was absent in the guest. Console access, actual kind-cluster recreation and nested KVM were not tested. No real credentials were used. Independent review is outstanding.

For a recreated kind cluster, follow `docs/development-vm.md` §Recreate the cluster. Delete only confirmed-obsolete local VM state, then create a fresh VM.
