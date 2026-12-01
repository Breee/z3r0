#!/bin/sh
# PoC 45 (#203): detail view for the workspace screen. Builds the program,
# checks drawn frames at three sizes, runs go test, then drives the real
# screen through a pseudo terminal while records are appended to gate.log.
# Nothing is changed on the machine outside a temporary directory.
set -eu
cd "$(dirname "$0")"
T=$(mktemp -d)
cleanup() {
	pkill -f "$T/" 2>/dev/null || true
	rm -rf "$T"
}
trap cleanup EXIT
go build -o "$T/poc45" .
S0=$T/state0
"$T/poc45" mkstate "$S0"

fails=0
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1: $(printf %s "$2" | tail -n 6)"; fails=$((fails+1)); }
has() { if printf %s "$2" | grep -q -- "$3"; then pass "$1"; else fail "$1" "$2"; fi; }
not() { if printf %s "$2" | grep -q -- "$3"; then fail "$1" "$2"; else pass "$1"; fi; }
frame() { "$T/poc45" frame "$@" | sed 's/\x1b\[[0-9;]*m//g'; }
fits() { # NAME WIDTH TEXT
	w=$(printf '%s\n' "$3" | LC_ALL=C.UTF-8 wc -L)
	if [ "$w" -le "$2" ]; then pass "$1"; else fail "$1" "widest line $w"; fi
}
high() { # NAME MAXLINES TEXT
	n=$(printf '%s\n' "$3" | wc -l)
	if [ "$n" -le "$2" ]; then pass "$1"; else fail "$1" "$n lines"; fi
}
pty() { SIZE=${SIZE:-24x80} TAIL=${TAIL:-4000} python3 ../32-k9s-style-tui/ptyrun.py "$@" 2>&1 || true; }

# 1 view stack, 2 tabs
has "stack: enter opens detail" "$(frame 80 24 overview)" 'workspaces > developer > overview'
has "stack: esc goes back" "$(frame 80 24 back)" '^ workspaces$'
has "tabs: four tabs" "$(frame 80 24 overview)" '1 Overview.*2 Activity.*3 Agent log.*4 Access'
has "tabs: 4 opens Access" "$(frame 80 24 access)" 'Grant: push to refs/heads/zero/\*'
has "tabs: right, tab go to agent log" "$(frame 80 24 tabs-next)" 'developer > agent log'
has "tabs: left wraps to access" "$(frame 80 24 tabs-prev)" 'developer > access'
has "tabs: shift+tab twice to agent log" "$(frame 80 24 tabs-shift)" 'developer > agent log'
has "tabs: left/right on agent keep text unscrolled" "$(frame 80 24 agent-left)" '│agent developer: started'
has "help: lists left, right, 1-4" "$(frame 120 30 help-detail)" '←/shift+tab.*prev tab'
has "help: lists next" "$(frame 120 30 help-detail)" '→/tab.*next tab'
not "keys: no [ or ] hint" "$(frame 120 30 help-detail)" '\[ \|\] next'
p=$(pty 'j|j|\r|\x1b[C|\x1b[C|\x1b[D|\t|\t|\x1b[Z|1|q' "$T/poc45" run "$S0")
# The renderer redraws only changed cells, so check text unique to each tab.
has "pty: right arrow to activity" "$p" 'following 40 lines'
has "pty: right arrow to agent log" "$p" 'agent developer: step'
has "pty: tab to access" "$p" 'Grant: push to refs/heads/zero'
has "pty: 1 back to overview" "$p" 'Status: running'
has "pty: exits 0" "$p" 'rc 0'

# 3 header
f=$(frame 120 30 activity)
has "header 120: logo left" "$f" '^▄▀▀▀▄'
has "header 120: wordmark" "$f" 'Z3R0'
has "header 120: part with reason" "$f" 'GitLab: not signed in (token in GITLAB_TOKEN is refused)'
has "header 120: identity, helper" "$(printf %s "$f" | grep -c 'Identity: on\|Helper: running')" '2'
has "header 120: key hints" "$f" '<esc> back'
f=$(frame 80 24 activity)
not "header 80: keys dropped" "$f" '<esc> back'
has "header 80: logo kept" "$f" 'Z3R0'
f=$(frame 66 24 activity)
not "header 66: logo dropped" "$f" 'Z3R0'
has "header 66: info kept" "$f" 'Helper: running'
not "header 50: block dropped" "$(frame 50 18 activity)" 'Helper:'

# 4 activity
f=$(frame 80 24 activity)
has "activity: following" "$f" 'following 40 lines'
has "activity: newest line at bottom" "$f" 'refused refs/heads/zero/f39'
f=$(frame 80 24 activity-paused)
has "activity: scroll up pauses" "$f" 'paused (G to follow)'
not "activity: paused view does not move" "$f" 'refs/heads/NEW'
has "activity: G follows" "$(frame 80 24 activity-back)" 'following'
c=$("$T/poc45" frame 80 24 activity)
has "activity: deny is red" "$c" "$(printf '\033\\[91mdeny')"
has "activity: allow is green" "$c" "$(printf '\033\\[92mallow')"

# 5 agent log frames
has "agent: nowrap cuts" "$(frame 80 24 agent)" 'nowrap'
has "agent: w wraps" "$(frame 80 24 agent-wrap)" 'END-OF-LONG'

# 6 confirm
f=$(frame 80 24 confirm)
has "confirm: default Cancel" "$f" '\[Cancel\]'
has "confirm: asks for the name" "$f" 'Type the name to confirm'
not "confirm: enter on Cancel does nothing" "$(frame 80 24 confirm-cancel)" 'would run'
f=$(frame 80 24 confirm-wrong)
has "confirm: wrong name refused" "$f" 'type the name to remove'
not "confirm: wrong name no rm" "$f" 'would run'
has "confirm: typed name runs rm" "$(frame 80 24 confirm-typed)" 'would run: zero -c developer rm'

# 7 one key map
has "keys: hint line from key map" "$(frame 80 24 activity)" 'esc back • ←/→ 1-4 tab • G follow • ? help'
has "keys: help from key map" "$(frame 80 24 help)" 'enter open'

# 8 sizes and NO_COLOR
for s in list help overview access activity activity-paused agent agent-wrap confirm confirm-wrong; do
	for sz in "120 30" "80 24" "50 18"; do
		set -- $sz
		f=$(frame "$1" "$2" "$s")
		fits "$1x$2 $s width" "$1" "$f"
		high "$1x$2 $s height" "$2" "$f"
	done
done
n=0
for s in list activity agent confirm help; do
	n=$((n + $(NO_COLOR=1 "$T/poc45" frame 80 24 $s | grep -c "$(printf '\033')" || true)))
done
[ "$n" = 0 ] && pass "NO_COLOR: no escape codes" || fail "NO_COLOR: no escape codes" "$n lines"

# 9 go test (teatest v2 + string checks)
o=$(go test -count=1 ./... 2>&1) && pass "go test (incl. teatest v2)" || fail "go test" "$o"

# live: tail, follow, agent child, back stops it
S=$T/state
"$T/poc45" mkstate "$S"
G=$S/developer/gate.log
rec() { printf '{"time":"2026-12-01T13:00:00Z","sandbox":"developer","decision":"%s","ref":"%s","old":"a","new":"b","reason":"live"}\n' "$1" "$2" >>"$G"; }
(
	sleep 3.6; rec deny refs/heads/LIVE-1
	sleep 2.2; rec allow refs/heads/LIVE-PAUSED
	sleep 1.3; : >"$G"; sleep 0.3; rec granted refs/heads/AFTER-TRUNC
) &
# j j enter 2 _ _ k k _ G _ _ 3 _ w _ esc _ q   (each step ~0.7 s)
p=$(pty 'j|j|\r|2|||k|k||G|||3||w||\x1b||q' "$T/poc45" run "$S")
wait
has "live: appended record shown" "$p" 'refs/heads/LIVE-1'
has "live: scroll up shows paused" "$p" 'paused (G to follow)'
has "live: G shows following" "$p" 'following'
has "live: record after truncation shown" "$p" 'refs/heads/AFTER-TRUNC'
has "live: agent lines" "$p" 'agent developer: step'
has "live: wrap toggled" "$p" 'lines wrap'
has "live: exits 0" "$p" 'rc 0'
l=$(cat "$S/.poc45.log")
has "agent: started on tab open" "$l" 'agent started pid'
has "agent: esc ends the group" "$l" 'stop (back): agent group [0-9]* ended by SIGTERM'
p=$(pty '\r|3|||q' "$T/poc45" run "$S")
has "agent: quit ends the group" "$(cat "$S/.poc45.log")" 'stop (quit): agent group [0-9]* ended by SIGTERM'
if pgrep -f "$S/.child.sh" >/dev/null; then fail "no child left behind" "$(pgrep -af "$S/.child.sh")"; else pass "no child left behind"; fi
left=""
for g in $(sed -n 's/.*agent group \([0-9]*\) ended.*/\1/p' "$S/.poc45.log"); do
	left="$left$(pgrep -g "$g" || true)"
done
[ -z "$left" ] && pass "no process left in any agent group" || fail "no process left in any agent group" "$left"
p=$(pty 'x|apps|\t|\r' "$T/poc45" run "$S")
has "terminal: typed name prints rm" "$p" 'would run: zero -c apps rm'
p=$(pty 'x|\r|q' "$T/poc45" run "$S")
not "terminal: enter on Cancel no rm" "$p" 'would run'

set +e; "$T/poc45" run "$S" </dev/null >"$T/o" 2>&1; rc=$?; set -e
[ $rc = 2 ] && pass "no terminal: exit 2" || fail "no terminal: exit 2" "rc $rc $(cat "$T/o")"

echo "fails: $fails"
[ $fails -eq 0 ]
