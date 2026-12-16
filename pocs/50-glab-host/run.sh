#!/usr/bin/env bash
# PoC #239: which environment makes glab work in the checkouts zero makes.
# Needs glab logged in to gitlab.com on the host (gitlab.com answers 401 to
# anonymous API calls); reads the public project gitlab-org/cli only.
set -u
W=$(mktemp -d); trap 'rm -rf "$W"' EXIT
export GLAB_CHECK_UPDATE=false
P=gitlab-org/cli GATE=http://host.openshell.internal:18095/s/0123/gitlab-org/cli.git
glab version
try() { echo "== $1"; (cd "$2" && shift 2 && env "$@" 2>&1 | tr -s ' \n' | head -c 110; echo " [exit ${PIPESTATUS[0]}]"); }
git init -q "$W/gate" && git -C "$W/gate" remote add origin "$GATE"
git init -q "$W/other" && git -C "$W/other" remote add origin https://gitlab.com/gitlab-org/gitlab.git
git init -q "$W/two" && git -C "$W/two" remote add origin "$GATE" &&
	git -C "$W/two" remote add gitlab https://gitlab.com/$P.git && git -C "$W/two" remote set-url --push gitlab no-push
mkdir "$W/none"
try "1 origin = gate"                     "$W/gate"  glab mr list -P 1
try "2 origin = gate, GITLAB_HOST"        "$W/gate"  GITLAB_HOST=gitlab.com glab mr list -P 1
try "3 origin = gate, GITLAB_HOST+REPO"   "$W/gate"  GITLAB_HOST=gitlab.com GITLAB_REPO=gitlab.com/$P glab mr list -P 1
try "4 no repo, GITLAB_HOST, -R"          "$W/none"  GITLAB_HOST=gitlab.com glab mr list -P 1 -R $P
try "5 other checkout, GITLAB_REPO=cli"   "$W/other" GITLAB_HOST=gitlab.com GITLAB_REPO=gitlab.com/$P glab mr list -P 1
try "6 gate + fetch-only forge remote"    "$W/two"   GITLAB_HOST=gitlab.com glab mr list -P 1
