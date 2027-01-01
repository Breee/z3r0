#!/usr/bin/env bash
# Phase 1 exit check: a fresh dev VM follows the documented steps
# (docs/content/docs/install.md, getting-started.md) and must reach
# `sudo zero install`, `zero -w app up` and a green `zero doctor`.
# Prints PASS/FAIL per step. Stops at the first FAIL (later steps depend on it).
#
# usage: scripts/phase1-check.sh [VM_NAME]
#   VM_NAME defaults to phase1-<timestamp>. The VM is deleted on exit unless KEEP_VM=1.
# Known manual step, skipped: GitHub Copilot sign-in (`opencode auth login`).
# Needs: scripts/dev-vm prerequisites, a reachable KubeVirt cluster, a terminal (for the
# GitLab login: `glab auth login` inside the VM, prompted if not signed in) for `zero -w app up` (GLAB_HOST, default gitlab.com).
# GLAB_HOST=gitlab.localhost (stack GitLab behind Traefik): the script creates a throwaway
# user and public project with a root PAT (gitlab-toolbox rails runner), sets PHASE1_REPO,
# forwards loopback 443 to the Traefik NodePort in the VM, trusts the stack mkcert CA, logs glab in with the
# user's PAT, and deletes the user, project and PATs on exit.
set -uo pipefail

root=$(cd -- "$(dirname -- "$0")/.." && pwd)
dev_vm=$root/scripts/dev-vm
name=${1:-phase1-$(date +%Y%m%d%H%M%S)}
glab_host=${GLAB_HOST:-gitlab.com}
keep=${KEEP_VM:-0}
ssh_cmd=("$dev_vm" ssh "$name")
local_gitlab=0
# Root token only for the stack GitLab. Any other GLAB_HOST takes the remote path (#581).
[[ ${GLAB_HOST:-} == gitlab.localhost ]] && local_gitlab=1
kube=(kubectl --context kind-stack)
gl_user_id=''
gl_root_pat=''

pass=0
fail=0
cleanup() {
	if [[ $keep == 1 ]]; then
		printf 'VM kept: %s (delete with scripts/dev-vm delete %s)\n' "$name" "$name"
	else
		"$dev_vm" delete "$name" >/dev/null 2>&1 || true
	fi
	gitlab_cleanup
}
trap cleanup EXIT

# GitLab fixtures for GLAB_HOST=gitlab.localhost. The root PAT is never printed.
gl_rails() {
	"${kube[@]}" -n gitlab exec -i deploy/gitlab -c gitlab -- gitlab-rails runner -
}
gl_api() {
	local method=$1 path=$2 token=$3
	shift 3
	curl -fsS -X "$method" "https://$glab_host/api/v4$path" -H "PRIVATE-TOKEN: $token" "$@"
}
gitlab_setup() {
	gl_root_pat=$(printf '%s\n' "u = User.find_by_username('root'); t = u.personal_access_tokens.create!(name: 'phase1-root-$name', scopes: ['api'], expires_at: 1.day.from_now.to_date); puts \"TOKEN:#{t.token}\"" |
		gl_rails 2>/dev/null | sed -n 's/^TOKEN://p')
	[[ -n $gl_root_pat ]] || { printf 'FAIL precondition: could not mint root PAT on %s\n' "$glab_host"; exit 1; }
	local user_json user_pat
	user_json=$(gl_api POST /users "$gl_root_pat" -H 'Content-Type: application/json' \
		-d "{\"username\":\"$name\",\"email\":\"$name@example.com\",\"name\":\"phase1 $name\",\"force_random_password\":true,\"skip_confirmation\":true}") || { printf 'FAIL precondition: could not create user %s\n' "$name"; exit 1; }
	gl_user_id=$(jq -r .id <<<"$user_json")
	user_pat=$(gl_api POST "/users/$gl_user_id/personal_access_tokens" "$gl_root_pat" \
		-d "name=phase1-$name" -d 'scopes[]=api' -d "expires_at=$(date -d '+1 day' +%F)" | jq -r .token)
	[[ -n $user_pat && $user_pat != null ]] || { printf 'FAIL precondition: could not mint user PAT\n'; exit 1; }
	export GLAB_PAT=$user_pat
	PHASE1_REPO=$(gl_api POST /projects "$user_pat" -d "name=$name" -d 'visibility=public' -d 'initialize_with_readme=true' | jq -r .http_url_to_repo)
	export PHASE1_REPO
	printf 'gitlab fixtures: user %s, project %s\n' "$name" "$PHASE1_REPO"
}
gitlab_cleanup() {
	[[ $local_gitlab == 1 && -n $gl_root_pat ]] || return 0
	[[ -z $gl_user_id ]] || gl_api DELETE "/users/$gl_user_id?hard_delete=true" "$gl_root_pat" >/dev/null 2>&1 || true
	printf "User.find_by_username('root').personal_access_tokens.where(name: 'phase1-root-%s').destroy_all\n" "$name" | gl_rails >/dev/null 2>&1 || true
	gl_root_pat=''
}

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
if [[ $local_gitlab == 1 ]]; then
	command -v jq >/dev/null || { printf 'FAIL precondition: jq is required for GLAB_HOST\n'; exit 1; }
	gitlab_setup
fi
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

# GLAB_HOST=gitlab.localhost: curl resolves *.localhost to loopback itself, so the VM forwards
# loopback 443 to the Traefik NodePort on the kind node (socat systemd unit), and trusts the stack mkcert CA.
if [[ $local_gitlab == 1 ]]; then
	node_ip=$("${kube[@]}" get node -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
	node_port=$("${kube[@]}" -n traefik get svc traefik -o jsonpath='{.spec.ports[?(@.name=="websecure")].nodePort}')
	ca_file=$(mkcert -CAROOT)/rootCA.pem
	ca_b64=$(base64 -w0 "$ca_file")
	step "gitlab.localhost reaches Traefik via loopback forward and is trusted in the VM" "
		sudo apt-get update >/dev/null && sudo apt-get install -y socat >/dev/null &&
		sudo tee /etc/systemd/system/traefik-forward.service >/dev/null <<UNIT
[Unit]
Description=forward loopback 443 to the Traefik NodePort
After=network-online.target

[Service]
ExecStart=/bin/sh -c 'socat TCP-LISTEN:443,fork,reuseaddr,bind=127.0.0.1 TCP:$node_ip:$node_port & socat TCP-LISTEN:443,fork,reuseaddr,bind=[::1] TCP:$node_ip:$node_port; wait'
Restart=always

[Install]
WantedBy=multi-user.target
UNIT
		sudo systemctl daemon-reload && sudo systemctl enable --now traefik-forward.service &&
		for h in gitlab.localhost litellm.localhost; do
			grep -q "^127.0.0.1 \$h\$" /etc/hosts || echo "127.0.0.1 \$h" | sudo tee -a /etc/hosts >/dev/null
		done &&
		sudo install -d /usr/local/share/ca-certificates && echo '$ca_b64' | base64 -d | sudo tee /usr/local/share/ca-certificates/stack-mkcert.crt >/dev/null &&
		sudo update-ca-certificates >/dev/null &&
		curl -fsS -o /dev/null https://gitlab.localhost/users/sign_in" || finish
fi

# install.md "1. Tools": make (apt), uniget, then the tools with it. Go 1.27 from go.dev/dl.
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

# install.md "1. Tools": sudo uniget update / install openshell / install podman uidmap; check versions.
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

# install.md "2. zero" and "3. Set up this computer": make build, install binaries, sudo zero install.
step "make build (zero, zero-cp)" '
	export PATH=/usr/local/go/bin:$PATH
	cd /home/ubuntu/zero-src && make build && test -x bin/zero && test -x bin/zero-cp' || finish

step "install zero and zero-cp to /usr/local/bin" '
	cd /home/ubuntu/zero-src &&
	sudo install -m 0755 bin/zero bin/zero-cp /usr/local/bin/ &&
	zero version' || finish

step "sudo zero install" '
	sudo zero install' || finish

# install.md "1. Tools": opencode (uniget) is the model runtime; its GitHub Copilot sign-in is the known manual step.
step "opencode installed (uniget)" 'sudo uniget install opencode && opencode --version' || finish
skip "opencode auth login (GitHub Copilot)"
step "glab installed" 'sudo uniget install glab && glab --version' || finish

# glab login needs a pasted token, so it runs in the terminal (ssh -t) when status fails.
glab_status() {
	"${ssh_cmd[@]}" "bash -lc $(printf '%q' "glab auth status --hostname $glab_host")" >/dev/null 2>&1
}
if [[ -n ${GLAB_PAT:-} ]]; then
	step "glab logged in to $glab_host with the throwaway user PAT" "
		printf '%s' '$GLAB_PAT' | glab auth login --hostname $glab_host --stdin >/dev/null" || finish
elif ! glab_status; then
	if [[ ! -t 0 ]]; then
		fail=$((fail + 1))
		printf 'FAIL glab signed in to %s: not signed in, and no TTY to run glab auth login (run this script from a terminal)\n' "$glab_host"
		finish
	fi
	"${ssh_cmd[@]}" -t "bash -lc $(printf '%q' "glab auth login --hostname $glab_host")" || true
fi
step "glab signed in to $glab_host" "glab auth status --hostname $glab_host" || finish

# getting-started.md "1. Record the workspace and start it": clone the GitLab project into the VM.
step "clone $PHASE1_REPO as app" "
	git clone -q '$PHASE1_REPO' /home/ubuntu/app && cd /home/ubuntu/app && git remote -v" || finish

step "zero workspace create app" '
	cd /home/ubuntu/app && zero workspace create app' || finish

# getting-started.md step 1: zero -w app up. --approve accepts the policy defaults without asking.
step "zero -w app up --approve" '
	cd /home/ubuntu/app && zero -w app up --approve' || finish

# install.md "5. Check": cd /tmp && zero doctor, must be green (no FAIL line).
# The only allowed FAIL is the known manual GitHub Copilot sign-in (skipped above, install.md "4. Sign in").
step "zero doctor green (except the manual Copilot sign-in)" '
	cd /tmp && out=$(zero doctor 2>&1); echo "$out"; ! grep "FAIL" <<<"$out" | grep -qv "model sign-in: opencode"' || finish

finish
