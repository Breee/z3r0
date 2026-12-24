#!/bin/sh
# PoC 53 (#250): OpenCode on AX v0.4.0 / Agent Substrate v1.1.0.
# Existing cluster only: ax and kubectl are configured for its AX installation.
set -eu
cd "$(dirname "$0")"
CONTEXT=${CONTEXT:?set CONTEXT to your kube context}
NAMESPACE=${NAMESPACE:-ax-system}
DIR=$(mktemp -d)
FORWARD=
PROXY=
ssh() { ax --context "$CONTEXT" -n "$NAMESPACE" ssh "$@"; }
stop() { [ -z "$1" ] || kill "$1" 2>/dev/null || true; }
cleanup() {
  stop "$PROXY"; stop "$FORWARD"
  for kind_name in task/zero-opencode-poc task/zero-opencode-poc-egress gateway/zero-opencode-poc-gw; do
    ax --context "$CONTEXT" -n "$NAMESPACE" delete "${kind_name%/*}" "${kind_name#*/}" >/dev/null 2>&1 || true
  done
  rm -rf "$DIR"
}
trap cleanup EXIT INT TERM HUP

ax --context "$CONTEXT" -n "$NAMESPACE" apply -f manifests.yaml
ax --context "$CONTEXT" -n "$NAMESPACE" resume task zero-opencode-poc
ax --context "$CONTEXT" -n "$NAMESPACE" resume task zero-opencode-poc-egress
version=$(ssh zero-opencode-poc -- opencode --version)
printf 'PASS OpenCode SSH: %s\n' "$version"

if ssh zero-opencode-poc -- curl -fsS --max-time 10 https://example.org >/dev/null 2>&1; then
  echo 'FAIL Task without Gateway has egress' >&2; exit 1
fi
printf 'PASS no Gateway denies egress\n'
ssh zero-opencode-poc-egress -- curl -fsS --max-time 20 -o /dev/null https://example.com
printf 'PASS Gateway permits listed HTTPS host\n'
if ssh zero-opencode-poc-egress -- curl -fsS --max-time 10 https://example.org >/dev/null 2>&1; then
  echo 'FAIL Gateway permits unlisted host' >&2; exit 1
fi
printf 'PASS Gateway denies unlisted host\n'

ssh zero-opencode-poc -- sh -c 'echo retained > /workspace/ax-persistence-test'
ax --context "$CONTEXT" -n "$NAMESPACE" suspend task zero-opencode-poc
ax --context "$CONTEXT" -n "$NAMESPACE" resume task zero-opencode-poc
ssh zero-opencode-poc -- grep -qx retained /workspace/ax-persistence-test
printf 'PASS suspend/resume retains /workspace\n'

ssh zero-opencode-poc -- sh -c 'nohup opencode serve --hostname 0.0.0.0 --port 4096 >/workspace/opencode.log 2>&1 &'
# An SSH call refreshes AX's short-lived router client certificate cache.
cache=$(find "$HOME/.ax/tunnels/router-tls" -name '*-router-tls.json' -type f | head -n1)
[ -n "$cache" ] || { echo 'FAIL no AX router TLS cache' >&2; exit 1; }
go build -o "$DIR/connect" ./connect.go
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'; }
router_port=$(free_port)
web_port=$(free_port)
kubectl --context "$CONTEXT" -n ate-system port-forward --address 127.0.0.1 "svc/atenet-router" "$router_port:8444" >"$DIR/forward.log" 2>&1 & FORWARD=$!
"$DIR/connect" -cache "$cache" -router "127.0.0.1:$router_port" -listen "127.0.0.1:$web_port" >"$DIR/connect.log" 2>&1 & PROXY=$!
i=0
until curl -fsS --max-time 5 "http://127.0.0.1:$web_port/" 2>/dev/null | grep -q '<title.*OpenCode'; do
  i=$((i+1)); [ "$i" -lt 30 ] || { cat "$DIR/connect.log" >&2; echo 'FAIL OpenCode web through ATE CONNECT' >&2; exit 1; }
  sleep 1
done
printf 'PASS OpenCode web UI through authenticated ATE HTTP/2 CONNECT\n'
