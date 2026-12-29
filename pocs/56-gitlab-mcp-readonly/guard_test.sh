#!/usr/bin/env bash
# Offline test of run.sh's GitLab URL guard. Lookalike hosts must be refused before any API call.
set -u
cd "$(dirname "$0")"
FAILED=0
for u in https://gitlab.localhost.evil.example https://gitlab.localhost.evil.example/ https://gitlab.localhost@evil.example https://gitlab.localhostx http://gitlab.localhost; do
    out=$(GL=$u SECRETS=/nonexistent bash run.sh 2>&1); rc=$?
    if [ $rc -eq 1 ] && printf '%s' "$out" | grep -q 'refusing non-local GitLab'; then echo "PASS refused $u"; else echo "FAIL not refused $u: $out"; FAILED=1; fi
done
# the real host passes the guard (it then stops on the missing secrets file, not on the guard)
out=$(GL=https://gitlab.localhost SECRETS=/nonexistent bash run.sh 2>&1); rc=$?
if printf '%s' "$out" | grep -q 'refusing non-local'; then echo "FAIL real host refused"; FAILED=1; else echo "PASS real host passes guard"; fi
[ $FAILED = 0 ] && echo "RESULT: PASS" || echo "RESULT: FAIL"
exit $FAILED
