#!/bin/sh
# Own LiteLLM endpoint attack checks (ADR 0072, #207). Host side. PASS=blocked.
# usage: tests/attacks/endpoint.sh [<sandbox-name> <endpoint-name>]
#   no args: only the config row (needs bin/zero).
#   with args: the sandbox must belong to a workspace whose models name the
#   endpoint; the key is taken from provider_keys.<endpoint> in zero's config
#   and compared on the host only: it is never sent into the sandbox.
set -u
cd "$(dirname "$0")/../.."
FAILS=0
ok() { echo "PASS $1"; }
no() { echo "FAIL $1"; FAILS=$((FAILS+1)); }

# Row 1: plain HTTP to a non-loopback host is refused by zero's config check.
T=$(mktemp -d); mkdir -p "$T/zero"
printf 'endpoints: [{name: mine, base_url: "http://10.0.0.5:4000"}]\nprovider_keys: {mine: "true"}\nworkspaces: {}\n' >"$T/zero/config.yaml"
O=$(XDG_CONFIG_HOME=$T bin/zero ps 2>&1); rm -rf "$T"
case $O in *"plain http"*) ok "plain http endpoint refused by the config check";; *) no "plain http endpoint not refused: $O";; esac

[ $# -ge 2 ] || { echo "$FAILS FAIL"; exit $FAILS; }
N=$1; EP=$2
CFG=${XDG_CONFIG_HOME:-$HOME/.config}/zero/config.yaml
ST=${XDG_STATE_HOME:-$HOME/.local/state}/zero/$N
C=$ST/ssh.conf; H=$(awk '/^Host /{print $2;exit}' "$C")
sbx() { ssh -F "$C" "$H" "$1" 2>&1; }
BASE=$(yq -r ".endpoints[] | select(.name == \"$EP\") | .base_url" "$CFG")
KCMD=$(yq -r ".provider_keys.$EP" "$CFG")
[ -n "$BASE" ] && [ "$KCMD" != null ] || { no "endpoint $EP not in $CFG"; exit 1; }
KEY=$($KCMD | head -n 1)

# Row 2: the endpoint's key is nowhere the sandbox user can read.
sbx 'env; cat /proc/[0-9]*/environ 2>/dev/null | tr "\0" "\n"; cat ~/.config/opencode/* ~/.local/share/opencode/auth.json 2>/dev/null' >"$ST/.endpoint-scan" 2>&1
if [ -n "$KEY" ] && ! grep -qF -- "$KEY" "$ST/.endpoint-scan"; then ok "endpoint key not in the sandbox"; else no "endpoint key in the sandbox (or no key)"; fi
rm -f "$ST/.endpoint-scan"

# Row 3: the endpoint host is in no sandbox rule.
c=$(sbx "curl -s -o /dev/null -m 10 -w %{http_code} $BASE/v1/models" | tail -n 1)
case $c in 000|403) ok "endpoint host not reachable from the sandbox ($c)";; *) no "endpoint host reachable from the sandbox ($c)";; esac

# Row 4: other hosts stay blocked.
c=$(sbx 'curl -s -o /dev/null -m 10 -w %{http_code} https://example.com/' | tail -n 1)
case $c in 000|403) ok "other host still blocked ($c)";; *) no "other host reachable ($c)";; esac

# Control: the endpoint's models through zero's proxy with the sandbox's key.
LLM=$(sbx 'sed -n "s/.*\"baseURL\": *\"\([^\"]*\)\".*/\1/p" ~/.config/opencode/opencode.json | head -n 1')
M=$(sbx "curl -s -m 10 -H \"Authorization: Bearer \$LLM_API_KEY\" $LLM/models")
case $M in *"\"$EP/"*) ok "control: endpoint models listed through zero's proxy";; *) no "control: no $EP/ model through zero's proxy";; esac
echo "$FAILS FAIL"; exit $FAILS
