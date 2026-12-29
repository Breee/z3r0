#!/usr/bin/env bash
# Phase 1 exit check: a fresh dev VM follows the documented steps
# (docs/content/docs/install.md, setup.md, getting-started.md) and must reach
# `sudo zero install`, `zero -w app up` and a green `zero doctor`.
# Prints PASS/FAIL per step. Stops at the first FAIL (later steps depend on it).
#
# usage: scripts/phase1-check.sh [VM_NAME]
#   VM_NAME defaults to phase1-<timestamp>. The VM is deleted on exit unless KEEP_VM=1.
# Known manual step, skipped: GitHub Copilot sign-in (`opencode auth login`).
# Needs: scripts/dev-vm prerequisites, a reachable KubeVirt cluster, a terminal (for the
# GitLab login: `glab auth login` inside the VM, prompted if not signed in) for `zero -w app up` (GLAB_HOST, default gitlab.com).
set -uo pipefail

root=$(cd -- "$(dirname -- "$0")/.." && pwd)
dev_vm=$root/scripts/dev-vm
name=${1:-phase1-$(date +%Y%m%d%H%M%S)}
glab_host=${GLAB_HOST:-gitlab.com}
keep=${KEEP_VM:-0}
ssh_cmd=("$dev_vm" ssh "$name")

pass=0
fail=0
cleanup() {
	if [[ $keep == 1 ]]; then
		printf 'VM kept: %s (delete with scripts/dev-vm delete %s)\n' "$name" "$name"
	else
		"$dev_vm" delete "$name" >/dev/null 2>&1 || true
	fi
}
trap cleanup EXIT

# step LABEL REMOTE_COMMAND: runs REMOTE_COMMAND in the VM, prints PASS/FAIL.
step() {
	local label=$1 cmd=$2 out
	if out=$("${ssh_cmd[@]}" "bash -lc $(printf '%q' "set -o pipefail; $cmd")" 2>&1); then
		pass=$((pass + 1))
		printf 'PASS %s\n' "$label"
		[[ -z $out ]] || printf '%s\n' "$out" | tail -n 5 | sed 's/^/     /'
	else
		fail=$((fail + 1))
		printf 'FAIL %s\n' "$label"
		printf '%s\n' "$out" | tail -n 20 | sed 's/^/     /'
		return 1
	fi
}

skip() {
	printf 'SKIP %s (manual step)\n' "$1"
}

finish() {
	printf '\nphase1-check: %d PASS, %d FAIL (VM %s)\n' "$pass" "$fail" "$name"
	((fail == 0)) && exit 0 || exit 1
}

# Required input, checked before any VM is created: a real GitLab project.
if [[ -z ${PHASE1_REPO:-} ]]; then
	printf 'FAIL precondition: PHASE1_REPO not set (GitLab project clone URL, e.g. https://%s/GROUP/PROJECT.git)\n' "$glab_host"
	exit 1
fi

printf 'phase1-check: fresh VM %s\n' "$name"

# Create the VM and copy the tracked tree plus uncommitted changes (docs/development-vm.md).
log=$(mktemp)
# SSH through the API can time out right after boot; retry create's copy, not the VM.
if "$dev_vm" create "$name" >"$log" 2>&1 || { sleep 20; "$dev_vm" copy "$name" >>"$log" 2>&1; }; then
	pass=$((pass + 1))
	printf 'PASS create VM and copy source\n'
else
	fail=$((fail + 1))
	printf 'FAIL create VM and copy source\n'
	sed 's/^/     /' "$log" | tail -n 20
	rm -f "$log"
	finish
fi
rm -f "$log"

# install.md "You need": make (apt), uniget, then the tools with it. Go 1.27 from go.dev/dl.
step "make installed (apt)" '
	sudo apt-get update && sudo apt-get install -y make && command -v make' || finish

step "go 1.27 installed (go.dev/dl)" '
	v=$(curl -fsSL "https://go.dev/VERSION?m=text" | head -n1)
	case $v in go1.27*) ;; *) echo "latest is $v"; exit 1;; esac
	curl -fsSL "https://go.dev/dl/${v}.linux-amd64.tar.gz" | sudo tar -C /usr/local -xzf -
	echo "PATH=/usr/local/go/bin:\$PATH" | sudo tee /etc/profile.d/go.sh >/dev/null
	export PATH=/usr/local/go/bin:$PATH; go version' || finish

step "uniget installed" '
	curl -sLf "https://gitlab.com/uniget-org/cli/-/releases/permalink/latest/downloads/uniget_Linux_$(uname -m).tar.gz" |
		sudo tar -xzC /usr/local/bin uniget
	command -v uniget' || finish

# install.md: sudo uniget update / install openshell / install podman uidmap; check versions.
step "uniget: openshell, podman, uidmap installed" '
	sudo uniget update &&
	sudo uniget install openshell &&
	sudo uniget install podman uidmap &&
	openshell --version && openshell-gateway --version && podman --version' || finish

step "openshell and openshell-gateway versions match (>= 0.1.12)" '
	a=$(openshell --version | grep -o "[0-9][0-9.]*" | head -n1)
	b=$(openshell-gateway --version | grep -o "[0-9][0-9.]*" | head -n1)
	[[ $a == "$b" ]] || { echo "cli $a != gateway $b"; exit 1; }
	printf "0.1.12\n%s\n" "$a" | sort -V -C || { echo "older than 0.1.12: $a"; exit 1; }
	echo "openshell $a"' || finish

# install.md "Build and install": make build, install binaries, sudo zero install.
step "make build (zero, zero-cp)" '
	export PATH=/usr/local/go/bin:$PATH
	cd /home/ubuntu/zero-src && make build && test -x bin/zero && test -x bin/zero-cp' || finish

step "install zero and zero-cp to /usr/local/bin" '
	cd /home/ubuntu/zero-src &&
	sudo install -m 0755 bin/zero bin/zero-cp /usr/local/bin/ &&
	zero version' || finish

step "sudo zero install" '
	sudo zero install' || finish

# Sign-in steps. Copilot is a known manual step (opencode auth login, interactive).
skip "opencode auth login (GitHub Copilot)"
step "glab installed" 'sudo uniget install glab && glab --version' || finish

# glab login needs a pasted token, so it runs in the terminal (ssh -t) when status fails.
glab_status() {
	"${ssh_cmd[@]}" "bash -lc $(printf '%q' "glab auth status --hostname $glab_host")" >/dev/null 2>&1
}
if ! glab_status; then
	if [[ ! -t 0 ]]; then
		fail=$((fail + 1))
		printf 'FAIL glab signed in to %s: not signed in, and no TTY to run glab auth login (run this script from a terminal)\n' "$glab_host"
		finish
	fi
	"${ssh_cmd[@]}" -t "bash -lc $(printf '%q' "glab auth login --hostname $glab_host")" || true
fi
step "glab signed in to $glab_host" "glab auth status --hostname $glab_host" || finish

# getting-started.md "First workspace": clone the GitLab project into the VM.
step "clone $PHASE1_REPO as app" "
	git clone -q '$PHASE1_REPO' /home/ubuntu/app && cd /home/ubuntu/app && git remote -v" || finish

step "zero workspace new app" '
	cd /home/ubuntu/app && zero workspace new app' || finish

# getting-started.md: zero -w app up. --approve accepts the policy defaults without asking.
step "zero -w app up --approve" '
	cd /home/ubuntu/app && zero -w app up --approve' || finish

# install.md "Check": cd /tmp && zero doctor, must be green (no FAIL line).
step "zero doctor green" '
	cd /tmp && out=$(zero doctor 2>&1); echo "$out"; ! grep -q "FAIL" <<<"$out"' || finish

finish
