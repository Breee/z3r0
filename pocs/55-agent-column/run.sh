#!/usr/bin/env bash
# PoC 55: which agent runs in a sandbox, read from /proc (#393).
# Runs a throwaway container with fake command lines; no zero state is touched.
set -u
H=$(mktemp -d); export HOME=$H XDG_RUNTIME_DIR=$H/run; mkdir -p "$XDG_RUNTIME_DIR"
SCAN='for f in /proc/[0-9]*/cmdline; do tr "\0" " " < "$f" 2>/dev/null; echo; done'
for tool in podman docker; do
  command -v "$tool" >/dev/null || { echo "$tool: not installed"; continue; }
  "$tool" rm -f poc55 >/dev/null 2>&1
  "$tool" run -d --name poc55 docker.io/library/alpine:3 sh -c 'sleep 300' >/dev/null 2>&1 || { echo "$tool: no run"; continue; }
  echo "== $tool: scan with nothing running (busybox only)"
  "$tool" exec poc55 sh -c "$SCAN" | sed 's/ *$//' | grep -v '^$'
  "$tool" exec poc55 sh -c 'cp /bin/sleep /tmp/opencode && (/tmp/opencode 300 &)'
  sleep 1
  echo "== $tool: scan with /tmp/opencode running (a file named opencode)"
  "$tool" exec poc55 sh -c "$SCAN" | sed 's/ *$//' | grep -v '^$' | grep -i 'opencode\|sleep'
  "$tool" rm -f poc55 >/dev/null 2>&1
done
podman unshare rm -rf "$H" 2>/dev/null || true
