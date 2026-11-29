#!/bin/sh
# PoC 38 (#194): a start from the workspace screen shows its steps inside it.
# Builds the program, checks drawn frames with a canned child and drives the
# real screen with a stand-in child through a pseudo terminal. Nothing is
# changed on the machine.
set -eu
cd "$(dirname "$0")"
T=$(mktemp -d)
trap 'rm -rf "$T"' EXIT
go build -o "$T/poc38" .

fails=0
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1: $(printf %s "$2" | tail -n 6)"; fails=$((fails+1)); }
has() { if printf %s "$2" | grep -q -- "$3"; then pass "$1"; else fail "$1" "$2"; fi; }
not() { if printf %s "$2" | grep -q -- "$3"; then fail "$1" "$2"; else pass "$1"; fi; }
frame() { "$T/poc38" frame "$@" | sed 's/\x1b\[[0-9;]*m//g'; }
fits() { # NAME WIDTH TEXT
	w=$(printf '%s\n' "$3" | LC_ALL=C.UTF-8 wc -L)
	if [ "$w" -le "$2" ]; then pass "$1"; else fail "$1" "widest line $w"; fi
}
high() { # NAME MAXLINES TEXT
	n=$(printf '%s\n' "$3" | wc -l)
	if [ "$n" -le "$2" ]; then pass "$1"; else fail "$1" "$n lines"; fi
}
pty() { SIZE=${SIZE:-24x80} TAIL=${TAIL:-30} python3 ../32-k9s-style-tui/ptyrun.py "$@" 2>&1 || true; }

f=$(frame 80 24 ok-midway)
has "midway: box title" "$f" 'start(zero-demo)'
has "midway: steps shown" "$f" 'check gateway'
has "midway: running step has seconds" "$f" 'start sandbox.*[0-9]s'
has "midway: done step has a check" "$f" '✓'
fits "80x24: midway fits the width" 80 "$f"
high "80x24: midway fits the height" 24 "$f"

f=$(frame 80 24 ok)
has "ok: ready" "$f" 'ready'
has "ok: enter back" "$f" 'enter back'
fits "80x24: ok fits the width" 80 "$f"

f=$(frame 80 24 fail)
has "fail: cross" "$f" '✗'
has "fail: start failed" "$f" 'start failed'
has "fail: error line" "$f" 'runtime is missing'
has "fail: error line wrapped" "$f" 'install a container'
not "fail: old output dropped" "$f" 'old line that scrolls away'
has "fail: enter back" "$f" 'enter back'
fits "80x24: fail fits the width" 80 "$f"
high "80x24: fail fits the height" 24 "$f"

f=$(frame 80 24 widen)
has "widen: widening lines" "$f" 'policy widens for zero-demo'
has "widen: network line" "$f" 'network example.org'
has "widen: approve hint" "$f" 'press a to see and approve them in the terminal'
fits "80x24: widen fits the width" 80 "$f"
high "80x24: widen fits the height" 24 "$f"

f=$(frame 50 18 ok-midway)
fits "50x18: midway fits the width" 50 "$f"
high "50x18: midway fits the height" 18 "$f"

f=$(frame 50 18 fail)
has "50x18: cross" "$f" '✗'
has "50x18: error line wraps" "$f" 'install a container'
fits "50x18: fail fits the width" 50 "$f"
high "50x18: fail fits the height" 18 "$f"

f=$(frame 50 18 widen)
has "50x18: approve hint" "$f" 'approve'
fits "50x18: widen fits the width" 50 "$f"
high "50x18: widen fits the height" 18 "$f"

p=$(SIZE=24x80 pty '|\r' "$T/poc38" ok)
has "terminal: ok shows the steps" "$p" 'check gateway'
has "terminal: ok ends ready" "$p" 'ready'
has "terminal: ok exits 0" "$p" 'rc 0'

p=$(SIZE=24x80 pty '|\r' "$T/poc38" fail)
has "terminal: fail shows the cross" "$p" '✗'
has "terminal: fail shows the failure" "$p" 'start failed'
has "terminal: fail exits 1" "$p" 'rc 1'

p=$(SIZE=24x80 pty '|a' "$T/poc38" widen)
has "terminal: widen shows the hint" "$p" 'press a to see and approve'
has "terminal: a hands back to the terminal" "$p" 'would run: zero -c zero-demo up (in the terminal)'

set +e; "$T/poc38" </dev/null >"$T/o" 2>&1; rc=$?; set -e
[ $rc = 2 ] && pass "no terminal: exit 2" || fail "no terminal: exit 2" "rc $rc $(cat "$T/o")"

echo "fails: $fails"
[ $fails -eq 0 ]
