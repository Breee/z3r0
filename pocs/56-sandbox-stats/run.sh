#!/usr/bin/env bash
# PoC 56: what each container tool reports for a running sandbox (#394).
# Isolated HOME and XDG_RUNTIME_DIR; a throwaway alpine container per tool.
set -u
H=$(mktemp -d); export HOME=$H XDG_RUNTIME_DIR=$H/run; mkdir -p "$XDG_RUNTIME_DIR"
for tool in podman docker; do
  command -v "$tool" >/dev/null || { echo "$tool: not installed"; continue; }
  name=poc56-$tool
  "$tool" rm -f "$name" >/dev/null 2>&1
  "$tool" run -d --name "$name" docker.io/library/alpine:3 sh -c 'while :; do :; done' >/dev/null 2>&1 || { echo "$tool: no run"; continue; }
  sleep 3
  echo "== $tool stats --no-stream (fixed --format)"
  "$tool" stats --no-stream --format '{{.CPUPerc}}|{{.MemUsage}}' "$name"
  echo "== $tool ps names"
  "$tool" ps --format '{{.Names}}' | grep "$name"
  "$tool" rm -f "$name" >/dev/null 2>&1
done
echo "== vm: the MicroVM driver reports no CPU or memory to zero (no container; see README)"
podman unshare rm -rf "$H" 2>/dev/null || true
