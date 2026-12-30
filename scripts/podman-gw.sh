#!/bin/sh
# podman of the gateway user (default zero, F09). Dies when that user is missing:
# it never falls back to the caller's own podman store (fail closed, P3).
U="${GW_USER:-zero}"
id "$U" >/dev/null 2>&1 || { echo "podman-gw: gateway user $U is missing; run: sudo zero install" >&2; exit 1; }
cd / && exec sudo -u "$U" env HOME="$(getent passwd "$U" | cut -d: -f6)" XDG_RUNTIME_DIR="/run/user/$(id -u "$U")" podman "$@"
