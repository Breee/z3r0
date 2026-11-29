#!/bin/sh
# Stand-in for the plain lines zero writes to stderr when there is no
# terminal. Run directly: sh child.sh [ok|fail|widen].
set -u

step() {
	printf '%s ...\n' "$1" >&2
	sleep 0.3
	if [ "${2:-}" = fail ]; then
		printf '%s: failed (0.3s)\n' "$1" >&2
		return 1
	fi
	printf '%s: done (0.3s)\n' "$1" >&2
}

case "${1:-ok}" in
ok)
	step 'check gateway'
	printf 'gateway: docker-rootless\n' >&2
	step 'load policy'
	printf 'policy: default\n' >&2
	step 'start sandbox'
	printf 'image: pulled\n' >&2
	step 'open workspace'
	printf 'sandbox ready on port 41000\n' >&2
	step 'connect tools'
	printf 'tools: ok\n' >&2
	exit 0
	;;
fail)
	step 'check gateway'
	printf 'gateway: docker-rootless\n' >&2
	step 'load policy'
	printf 'policy: default\n' >&2
	if ! step 'start sandbox' fail; then
		printf 'zero: sandbox failed to start: the runtime is missing; install a container runtime with sudo zero install\n' >&2
		exit 1
	fi
	;;
widen)
	printf 'policy widens for zero-demo:\n' >&2
	printf '  + network example.org\n' >&2
	sleep 0.3
	printf 'zero: policy widening not approved: no terminal to ask at; run: zero -c zero-demo up --approve\n' >&2
	exit 1
	;;
*)
	printf 'poc38: unknown mode: %s\n' "${1:-}" >&2
	exit 2
	;;
esac
