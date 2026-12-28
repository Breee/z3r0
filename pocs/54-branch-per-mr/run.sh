#!/usr/bin/env bash
# PoC 54: one branch per merge request, zero/<topic>, updated only by the
# workspace that created it (ADR 0085, #230). Real pushes to gitlab.localhost
# through git; the decision per push is gate.CheckRefs (pocs/54-branch-per-mr/check)
# with the host ownership record. A refused push is never sent.
#
# Usage: TOKEN_FILE=/path/to/token pocs/54-branch-per-mr/run.sh
# The project must exist and be throwaway: it gets zero/* branches.
set -uo pipefail
cd "$(dirname "$0")/../.."
TOKEN_FILE=${TOKEN_FILE:?set TOKEN_FILE (token of a throwaway project)}
HOST=${HOST:-gitlab.localhost}
PROJECT=${PROJECT:-root/poc230-branches}
WS_A=${WS_A:-z-0123456789ab}
WS_B=${WS_B:-z-ba9876543210}
ZERO=0000000000000000000000000000000000000000
RUN=${RUN:-$(date +%s)}  # topics are unique per run: the project keeps the branches
W=$(mktemp -d /tmp/poc230.XXXXXX)
trap 'rm -rf "$W"' EXIT
export GIT_SSL_NO_VERIFY=1
URL="https://oauth2:$(cat "$TOKEN_FILE")@$HOST/$PROJECT.git"
CHECK="$W/check"
go build -o "$CHECK" ./pocs/54-branch-per-mr/check || exit 1
REC="$W/owners.json"; echo '{}' > "$REC"

# a local repo with two commits: the pushed objects
git init -q "$W/repo" && cd "$W/repo" || exit 1
git -c user.email=p@x -c user.name=poc commit -q --allow-empty -m one && A=$(git rev-parse HEAD)
git -c user.email=p@x -c user.name=poc commit -q --allow-empty -m two && B=$(git rev-parse HEAD)
cd - >/dev/null

pass=0; fail=0
remote_sha() { git ls-remote "$URL" "$1" 2>/dev/null | awk '{print $1}'; }
# step NAME WS OLD NEW REF WANT   WANT is allowed or refused
step() {
  local name=$1 ws=$2 old=$3 new=$4 ref=$5 want=$6 out rc got
  out=$(printf '%s %s %s\n' "$old" "$new" "$ref" | "$CHECK" "$ws" "$REC" 2>&1); rc=$?
  if [ $rc -eq 0 ]; then got=allowed; else got=refused; fi
  if [ "$got" != "$want" ]; then
    fail=$((fail+1)); echo "FAIL $name: want $want, gate $got: $out"; return
  fi
  if [ "$got" = refused ]; then
    pass=$((pass+1)); echo "PASS $name: refused by gate: $out"; return
  fi
  if (cd "$W/repo" && git push -q "$URL" "$new:$ref") 2>"$W/err"; then
    if [ "$old" = "$ZERO" ]; then python3 -c "import json,sys;p,r,w=sys.argv[1:];m=json.load(open(p));m[r]=w;json.dump(m,open(p,'w'))" "$REC" "$ref" "$ws"; fi
    pass=$((pass+1)); echo "PASS $name: allowed, forge took $ref"
  else
    fail=$((fail+1)); echo "FAIL $name: gate allowed, forge refused: $(tail -1 "$W/err")"
  fi
}

echo "== create and update (workspace A)"
step "A creates zero/fix-login"       "$WS_A" "$ZERO" "$A" refs/heads/zero/fix-login-$RUN allowed
step "A updates its own zero/fix-login" "$WS_A" "$A" "$B" refs/heads/zero/fix-login-$RUN allowed
echo "== the other workspace (B) and foreign branches"
step "B creates zero/fix-search"      "$WS_B" "$ZERO" "$A" refs/heads/zero/fix-search-$RUN allowed
step "B updates A's zero/fix-login"   "$WS_B" "$A" "$B" refs/heads/zero/fix-login-$RUN refused
step "A updates B's zero/fix-search"  "$WS_A" "$A" "$B" refs/heads/zero/fix-search-$RUN refused
step "B creates over A's topic"       "$WS_B" "$ZERO" "$A" refs/heads/zero/fix-login-$RUN refused
echo "== unrecorded branch (made on the forge by a person)"
git -C "$W/repo" push -q "$URL" "$A:refs/heads/zero/by-hand-$RUN" 2>/dev/null && echo "  (created by hand on the forge)"
step "A updates a branch it did not create" "$WS_A" "$A" "$B" refs/heads/zero/by-hand-$RUN refused
echo "== names and kinds"
step "second path segment"            "$WS_A" "$ZERO" "$A" refs/heads/zero/fix/deep-$RUN refused
step "free one-segment topic named like a workspace" "$WS_A" "$ZERO" "$A" refs/heads/zero/z-$RUN allowed
step "uppercase topic"                "$WS_A" "$ZERO" "$A" refs/heads/zero/Fix-$RUN refused
step "delete own branch"              "$WS_A" "$B" "$ZERO" refs/heads/zero/fix-login-$RUN refused
step "tag"                            "$WS_A" "$ZERO" "$A" refs/tags/zero-v1 refused
step "main"                           "$WS_A" "$A" "$B" refs/heads/main refused

echo "== forge state"
echo "remote zero/fix-login = $(remote_sha refs/heads/zero/fix-login-$RUN | cut -c1-12) (expect B: $(echo $B | cut -c1-12))"
echo "remote zero/fix-search = $(remote_sha refs/heads/zero/fix-search-$RUN | cut -c1-12) (expect A: $(echo $A | cut -c1-12))"
echo "remote zero/by-hand = $(remote_sha refs/heads/zero/by-hand-$RUN | cut -c1-12) (expect A, untouched)"
echo "RESULT $pass PASS, $fail FAIL"
[ $fail -eq 0 ]
