#!/bin/sh
# Install zero's host dependencies and zero itself (#224). Idempotent: installs
# only what is missing. Writes /etc/zero/setup.yaml only for paths given with
# --openshell-* flags; with none, the file is not touched.
#
#   scripts/setup.sh [--dry-run] [--openshell-cli PATH] [--openshell-gateway PATH] [--openshell-driver-dir PATH]
set -eu

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SETUP_FILE=/etc/zero/setup.yaml
dry=0
cli='' gateway='' driver_dir=''

die() {
	printf 'setup: %s\n' "$*" >&2; exit 1
}
say() { printf 'setup: %s\n' "$*"; }
# run: execute, or print when --dry-run.
run() {
	if [ "$dry" -eq 1 ]; then printf 'would run: %s\n' "$*"; else "$@"; fi
}
have() { command -v "$1" >/dev/null 2>&1; }

while [ $# -gt 0 ]; do
	case $1 in
	--dry-run) dry=1 ;;
	--openshell-cli)
		[ $# -ge 2 ] || die "$1 needs a path"
		cli=$2; shift
		;;
	--openshell-gateway)
		[ $# -ge 2 ] || die "$1 needs a path"
		gateway=$2; shift
		;;
	--openshell-driver-dir)
		[ $# -ge 2 ] || die "$1 needs a path"
		driver_dir=$2; shift
		;;
	-h | --help)
		sed -n '2,7p' "$0"; exit 0
		;;
	*) die "unknown argument: $1" ;;
	esac
	shift
done

# 1. uniget: installs OpenShell, podman and the rest (https://docs.uniget.dev).
have uniget || die "uniget not found; install it first: https://docs.uniget.dev (or see docs/content/docs/install.md for the release tarballs)"

# uniget tools this run installs are recorded in /var/lib/zero/uniget, so
# `sudo zero uninstall` removes exactly those (and no tool that was there before).
UNIGET_RECORD=/var/lib/zero/uniget
record() {
	run sudo install -d -m 0755 /var/lib/zero
	if [ "$dry" -eq 0 ]; then printf '%s\n' "$1" | sudo tee -a "$UNIGET_RECORD" >/dev/null; fi
}

# 2. OpenShell (CLI, gateway and drivers).
if have openshell && have openshell-gateway; then
	say "OpenShell present: $(openshell --version)"
else
	say "installing OpenShell with uniget"
	run sudo uniget install openshell
	record openshell
fi

# 3. Container tool.
if have podman; then
	say "podman present"
else
	say "installing podman with uniget"
	run sudo uniget install podman uidmap
	record podman
	record uidmap
fi

# 4. Build zero and put it on the PATH.
say "building zero"
if [ "$dry" -eq 0 ]; then
	(cd "$ROOT" && make build)
fi
run sudo install -m 0755 "$ROOT/bin/zero" /usr/local/bin/zero

# 5. Optional host setup: only the paths given on the command line.
if [ -n "$cli$gateway$driver_dir" ]; then
	say "writing $SETUP_FILE"
	tmp=$(mktemp)
	{
		printf '# host setup written by scripts/setup.sh (ADR 0073)\n'
		printf 'openshell:\n'
		[ -z "$cli" ] || printf '  cli: %s\n' "$cli"
		[ -z "$gateway" ] || printf '  gateway: %s\n' "$gateway"
		[ -z "$driver_dir" ] || printf '  driver_dir: %s\n' "$driver_dir"
	} >"$tmp"
	run sudo install -d -m 0755 /etc/zero
	run sudo install -m 0644 -o root -g root "$tmp" "$SETUP_FILE"
	rm -f "$tmp"
fi

# 6. Wire the host.
run sudo "$ROOT/bin/zero" install
say "done; next: zero doctor"
