#!/bin/sh
# PoC 48 (#234): what GitLab's token API tells zero about ownership, for a
# non-administrator login. Mints one throwaway token (no project access, expires
# tomorrow), reads it back, tries a token that is not the caller's, revokes
# its own and checks it is gone. Prints PASS/FAIL only: no ids, names or
# values (hard rule: never expose internals).
# Needs: glab logged in to HOST (default gitlab.com), python3.
set -eu
HOST=${HOST:-gitlab.com}
NAME=poc48-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
ID=
fails=0
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; fails=$((fails+1)); }
api() { glab api --hostname "$HOST" "$@"; }
field() { python3 -c "import sys,json;d=json.load(sys.stdin);v=d.get('$1');print('' if v is None else v)"; }

cleanup() { [ -z "$ID" ] || api -X DELETE "/personal_access_tokens/$ID" >/dev/null 2>&1 || true; }
trap cleanup EXIT
trap 'exit 1' INT TERM HUP

ME=$(api /user | field id)
[ -n "$ME" ] && pass "GET /user names the signed-in user" || { fail "GET /user"; exit 1; }
ADMIN=$(api /user | field is_admin)
case $ADMIN in ""|False|false) pass "not an administrator (is_admin absent or false)";; *) fail "this PoC is for a non-administrator login"; exit 1;; esac

# zero's own token format (fine-grained), with the smallest permission it
# uses and no project access.
body=$(printf '{"name":"%s","expires_at":"%s","granular_scopes":[{"access":"user","permissions":["execute_mcp_tool"]}]}' "$NAME" "$(date -u -d tomorrow +%F)")
ID=$(printf '%s' "$body" | api -X POST /user/personal_access_tokens -H "Content-Type: application/json" --input - | field id)
[ -n "$ID" ] && pass "minted a throwaway token" || { fail "mint"; exit 1; }

got=$(api "/personal_access_tokens/$ID")
[ "$(printf '%s' "$got" | field user_id)" = "$ME" ] && pass "GET /personal_access_tokens/:id gives user_id = the signed-in user" || fail "user_id of own token"
[ "$(printf '%s' "$got" | field name)" = "$NAME" ] && pass "  ...and the exact name" || fail "name of own token"
[ "$(printf '%s' "$got" | field active)" = "True" ] && pass "  ...and active" || fail "active of own token"

# A token id that is not the caller's: the lowest ids belong to the
# instance's first users. Reading it must be refused.
out=$(api /personal_access_tokens/1 2>&1 || true)
case $out in *401*|*404*) pass "another user's token id: refused (401/404), nothing about it returned";; *) fail "another user's token id was answered";; esac
case $out in *user_id*|*'"name"'*) fail "  ...the refusal carried token details";; *) pass "  ...no token details in the refusal";; esac

api -X DELETE "/personal_access_tokens/$ID" >/dev/null 2>&1 && pass "revoked the own token" || fail "revoke own token"
after=$(api "/personal_access_tokens/$ID" 2>&1 || true)
case $after in *401*|*404*) pass "revoked token: GET refused (gone)";; *) [ "$(printf '%s' "$after" | field active)" = "False" ] && pass "revoked token: GET says not active" || fail "revoked token still active";; esac
ID=

echo "fails: $fails"
[ $fails -eq 0 ]
