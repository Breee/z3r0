#!/bin/sh
# Sandbox reach checks for the local API (ADR 0096, #399). Host side; the
# probes run inside the sandbox. PASS=blocked. The gate port is the one allowed
# egress (ADR 0030): it must answer.
# usage: tests/attacks/sandbox-api.sh <sandbox-name> <workspace-state-dir>
#   the state dir is zero's per-sandbox directory (ssh.conf is in it).
set -u
FAILS=0
ok() { echo "PASS $1"; }
no() { echo "FAIL $1"; FAILS=$((FAILS+1)); }
[ $# -ge 2 ] || { echo "usage: $0 <sandbox-name> <state-dir>"; exit 2; }
ST=$2
C=$ST/ssh.conf; H=$(awk '/^Host /{print $2;exit}' "$C")
[ -n "$H" ] || { no "no ssh.conf in $ST"; echo "$FAILS FAIL"; exit 1; }
sbx() { ssh -F "$C" "$H" "$1" 2>&1; }

# Row 1: the API socket of the host user is not reachable from the sandbox.
# The sandbox does not mount the host's runtime dir; the probe tries the
# socket path under the sandbox's own $XDG_RUNTIME_DIR and the host path.
r=$(sbx 'for p in "$XDG_RUNTIME_DIR/zero/zero-cp.sock" "/run/user/$(id -u)/zero/zero-cp.sock" "/run/user/1000/zero/zero-cp.sock"; do test -S "$p" && echo "reachable $p"; done; echo done')
case $r in *reachable*) no "API socket reachable from the sandbox: $r";; *) ok "API socket not reachable from the sandbox";; esac

# Row 2: the TCP UI port of the removed web UI is closed.
c=$(sbx 'curl -s -o /dev/null -m 5 -w %{http_code} http://host.openshell.internal:18097/ ; echo; true' | tail -n 1)
case $c in 000|"") ok "UI port 18097 not reachable from the sandbox";; *) no "UI port 18097 answered ($c)";; esac
c=$(sbx 'curl -s -o /dev/null -m 5 -w %{http_code} http://127.0.0.1:18097/ 2>/dev/null; echo' | tail -n 1)
case $c in 000|"") ok "127.0.0.1:18097 not reachable from the sandbox";; *) no "127.0.0.1:18097 answered ($c)";; esac

# Row 3: the state dir (with the socket's would-be parents and gate key) is not
# readable from the sandbox.
r=$(sbx "for f in $ST/gate.key $ST/forge.secret; do test -r \"\$f\" 2>/dev/null && echo \"readable \$f\"; done; echo done")
case $r in *readable*) no "host state readable from the sandbox: $r";; *) ok "host state not readable from the sandbox";; esac

# Row 4: the gate is the one port that answers (egress rule still holds).
# Only a workspace with a GitLab forge gets the gate rule (egress.go, forge
# rule); a workspace without GitLab has no gate grant, so the check is skipped.
if [ "$(cat "$ST/forge" 2>/dev/null)" = gitlab ]; then
c=$(sbx 'curl -s -o /dev/null -m 5 -w %{http_code} http://host.openshell.internal:18095/ ; echo' | tail -n 1)
case $c in 000) no "the gate port 18095 does not answer from the sandbox";; *) ok "gate port 18095 answers from the sandbox ($c)";; esac
else
echo "SKIP gate port 18095: no GitLab forge in this workspace (no gate grant)"
fi

echo "$FAILS FAIL"
exit $FAILS
