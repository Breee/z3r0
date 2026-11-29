#!/bin/sh
# PoC 39 (#165): a localhost web UI edits a YAML config without letting
# another origin change anything, without losing comments or key order, and
# without a torn write. Builds a stand-in server, drives it with curl, and
# stops it by pid. Nothing outside this PoC's temp directory is changed.
set -eu
cd "$(dirname "$0")"

T=$(mktemp -d)
SERVER_PID=
cleanup() {
	[ -n "$SERVER_PID" ] && kill "$SERVER_PID" 2>/dev/null || true
	rm -rf "$T"
}
trap cleanup EXIT

fails=0
pass() { echo "PASS $1"; }
fail() { echo "FAIL $1: $2"; fails=$((fails+1)); }
curlx() { curl -sS --noproxy '*' "$@"; }

cat > "$T/config.yaml" <<'EOF'
# my zero config
current: app # the one I work on
workspaces:
  app:
    # the main repo
    directories: [/srv/app]
    models: [github_copilot/*]
    model: github_copilot/gpt-4o # default
    tools: [default]
  docs:
    directories: [/srv/docs]
EOF
cp "$T/config.yaml" "$T/before.yaml"

export ZERO_DIR="$T" ZERO_CONFIG="$T/config.yaml"
go build -o "$T/poc39" .

"$T/poc39" >"$T/server.log" 2>&1 &
SERVER_PID=$!

i=0
while [ ! -s "$T/addr" ] || [ ! -s "$T/code" ]; do
	i=$((i+1))
	if [ "$i" -gt 200 ]; then
		echo "FAIL server start: no addr/code file; $(cat "$T/server.log")"
		exit 1
	fi
	sleep 0.05
done
ADDR=$(cat "$T/addr")
PORT=${ADDR##*:}
CODE=$(cat "$T/code")
BASE="http://$ADDR"

# The code is written to a file, not printed.
if grep -q "$CODE" "$T/server.log"; then
	fail "one-time code not printed" "code found in server output"
else
	pass "one-time code not printed"
fi

# Enter: the one-time code makes a cookie + a token bound to that session.
curlx -c "$T/cookies" -o "$T/enter.json" -w '%{http_code}' >"$T/enter.status" \
	"$BASE/enter?code=$CODE"
TOKEN=$(sed -n 's/.*"token":"\([^"]*\)".*/\1/p' "$T/enter.json")
if [ "$(cat "$T/enter.status")" = 200 ] && [ "${#TOKEN}" -eq 64 ]; then
	pass "enter: 200 and a 32-byte hex token"
else
	fail "enter: 200 and a 32-byte hex token" "status $(cat "$T/enter.status") token ${TOKEN:-none}"
fi

st=$(curlx -o "$T/body" -w '%{http_code}' "$BASE/enter?code=$CODE")
if [ "$st" = 401 ]; then
	pass "one-time code works once"
else
	fail "one-time code works once" "second enter returned $st"
fi

edit() { # JSON URL
	json=$1; url=$2
	curlx -o "$T/body" -w '%{http_code}' -X POST -b "$T/cookies" \
		-H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
		--data "$json" "$url"
}

refuse() { # NAME WANT STATUS, then curl args
	n=$1; want=$2; shift 2
	before=$(sha256sum "$T/config.yaml" | cut -d' ' -f1)
	got=$(curlx -o "$T/body" -w '%{http_code}' "$@" 2>"$T/curlerr") || got="curl-error"
	after=$(sha256sum "$T/config.yaml" | cut -d' ' -f1)
	if [ "$got" = "$want" ] && [ "$before" = "$after" ]; then
		pass "$n"
	else
		fail "$n" "status=$got want=$want before=$before after=$after body=$(head -c 160 "$T/body" 2>/dev/null)"
	fi
}

hdrs() { # NAME HEADERFILE
	n=$1; f=$2; ok=1
	grep -qi '^cache-control: no-store' "$f" || ok=0
	grep -qi '^x-content-type-options: nosniff' "$f" || ok=0
	grep -qi '^x-frame-options: deny' "$f" || ok=0
	grep -qi "frame-ancestors 'none'" "$f" || ok=0
	grep -qi "default-src 'none'" "$f" || ok=0
	if [ "$ok" -eq 1 ]; then
		pass "$n"
	else
		fail "$n" "$(tr -d '\r' < "$f")"
	fi
}

# Same origin, cookie + token + JSON: the write happens.
st=$(edit '{"model":"github_copilot/gpt-4o-mini"}' "$BASE/api/workspace/app")
if [ "$st" = 200 ]; then
	pass "same origin edit: 200"
else
	fail "same origin edit: 200" "status $st body $(cat "$T/body")"
fi
if grep -Fq 'model: github_copilot/gpt-4o-mini' "$T/config.yaml"; then
	pass "file changed: new model"
else
	fail "file changed: new model" "$(cat "$T/config.yaml")"
fi

# Every comment of the sample survives.
for c in '# my zero config' '# the one I work on' '# the main repo' '# default'; do
	if grep -Fq -- "$c" "$T/config.yaml"; then
		pass "comment survives: $c"
	else
		fail "comment survives: $c" "$(cat "$T/config.yaml")"
	fi
done

# Key order: top level and inside app.
top=$(grep -E '^[A-Za-z_]+:' "$T/config.yaml" | sed -E 's/^([A-Za-z_]+):.*/\1/' | tr '\n' ',')
if [ "$top" = 'current,workspaces,' ]; then
	pass "top-level key order unchanged"
else
	fail "top-level key order unchanged" "$top"
fi
app=$(awk '/^  app:/{f=1;next} /^  [A-Za-z_]+:/{f=0} f && /^    [A-Za-z_]+:/{sub(/^    /,""); sub(/:.*/,""); printf "%s,", $0}' "$T/config.yaml")
if [ "$app" = 'directories,models,model,tools,' ]; then
	pass "app key order unchanged"
else
	fail "app key order unchanged" "$app"
fi

# Only the changed line differs.
diff -u "$T/before.yaml" "$T/config.yaml" >"$T/diff" || true
cat "$T/diff"
changed=$(grep -cE '^[+-][^+-]' "$T/diff" || true)
if [ "$changed" -eq 2 ]; then
	pass "diff: only the model line changed"
else
	fail "diff: only the model line changed" "$changed changed lines"
fi

# A new key is appended and the file still loads with KnownFields(true).
st=$(edit '{"instructions":["be explicit"]}' "$BASE/api/workspace/app")
if [ "$st" = 200 ] && grep -q 'instructions:' "$T/config.yaml"; then
	pass "new key instructions added"
else
	fail "new key instructions added" "status $st $(cat "$T/body")"
fi
if "$T/poc39" check "$T/config.yaml" >/dev/null 2>&1; then
	pass "file loads after adding a key"
else
	fail "file loads after adding a key" "$("$T/poc39" check "$T/config.yaml" 2>&1)"
fi

# The other changing route.
st=$(edit '{"current":"docs"}' "$BASE/api/current")
if [ "$st" = 200 ] && grep -Fq 'current: docs' "$T/config.yaml"; then
	pass "current changed to an existing workspace"
else
	fail "current changed to an existing workspace" "status $st $(cat "$T/body")"
fi

# Every refusal leaves the file byte-identical.
refuse "foreign Origin refused" 403 \
	-X POST -H 'Origin: https://evil.example' -b "$T/cookies" \
	-H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app"
refuse "Sec-Fetch-Site cross-site refused" 403 \
	-X POST -H 'Sec-Fetch-Site: cross-site' -b "$T/cookies" \
	-H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app"
refuse "missing token refused" 403 \
	-X POST -b "$T/cookies" -H 'Content-Type: application/json' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app"
refuse "wrong token refused" 403 \
	-X POST -b "$T/cookies" -H 'X-Zero-Token: deadbeef' -H 'Content-Type: application/json' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app"
refuse "missing cookie refused" 401 \
	-X POST -H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app"
refuse "foreign Host refused" 403 \
	-X POST -H "Host: evil.example:$PORT" -b "$T/cookies" \
	-H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app"
refuse "lookalike Host refused" 403 \
	-X POST -H "Host: 127.0.0.1.evil.example:$PORT" -b "$T/cookies" \
	-H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app"
refuse "GET on changing route refused" 405 \
	-b "$T/cookies" -H "X-Zero-Token: $TOKEN" "$BASE/api/workspace/app"
refuse "form content type refused" 415 \
	-X POST -b "$T/cookies" -H "X-Zero-Token: $TOKEN" \
	-H 'Content-Type: application/x-www-form-urlencoded' \
	--data 'model=x' "$BASE/api/workspace/app"
refuse "text/plain content type refused" 415 \
	-X POST -b "$T/cookies" -H "X-Zero-Token: $TOKEN" \
	-H 'Content-Type: text/plain' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app"
refuse "directories refused" 403 \
	-X POST -b "$T/cookies" -H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"directories":["/etc"]}' "$BASE/api/workspace/app"
if grep -qi 'widens what the agent can reach' "$T/body" && \
	grep -qi 'changed in the file by hand' "$T/body"; then
	pass "widen error text: directories"
else
	fail "widen error text: directories" "$(cat "$T/body")"
fi
refuse "provider_keys refused" 403 \
	-X POST -b "$T/cookies" -H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"provider_keys":{"x":"secret"}}' "$BASE/api/workspace/app"
if grep -qi 'widens what the agent can reach' "$T/body"; then
	pass "widen error text: provider_keys"
else
	fail "widen error text: provider_keys" "$(cat "$T/body")"
fi
refuse "tools refused" 403 \
	-X POST -b "$T/cookies" -H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"tools":["shell"]}' "$BASE/api/workspace/app"
refuse "unknown key refused" 403 \
	-X POST -b "$T/cookies" -H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"bogus":1}' "$BASE/api/workspace/app"
refuse "model outside workspace models refused" 403 \
	-X POST -b "$T/cookies" -H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"model":"evil/model"}' "$BASE/api/workspace/app"
refuse "current naming no workspace refused" 403 \
	-X POST -b "$T/cookies" -H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"current":"nowhere"}' "$BASE/api/current"

python3 -c 'import json; print(json.dumps({"model":"a"*70000}))' >"$T/big.json"
refuse "body over 64 KiB refused" 413 \
	-X POST -b "$T/cookies" -H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data-binary @"$T/big.json" "$BASE/api/workspace/app"

# Security headers on a refusal and on a success.
curlx -D "$T/h-refuse" -o /dev/null -X POST -b "$T/cookies" \
	-H 'Content-Type: application/json' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app" || true
hdrs "security headers on refusal" "$T/h-refuse"
curlx -D "$T/h-ok" -o /dev/null -X POST -b "$T/cookies" \
	-H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"model":"github_copilot/gpt-4o"}' "$BASE/api/workspace/app"
hdrs "security headers on success" "$T/h-ok"

# Atomic write: no temp file left, and the new file is mode 0600.
if [ -z "$(find "$T" -maxdepth 1 -name '.zero-config-*.tmp' -print)" ]; then
	pass "no leftover temp file"
else
	fail "no leftover temp file" "$(find "$T" -maxdepth 1 -name '.zero-config-*.tmp' -print)"
fi
mode=$(stat -c '%a' "$T/config.yaml")
if [ "$mode" = 600 ]; then
	pass "config mode 0600"
else
	fail "config mode 0600" "$mode"
fi

# Two changes at once: both land, so the lock serialized them.
curlx -o "$T/c1.body" -w '%{http_code}' -X POST -b "$T/cookies" \
	-H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"instructions":["from thread one"]}' "$BASE/api/workspace/app" \
	>"$T/c1.status" 2>&1 &
p1=$!
curlx -o "$T/c2.body" -w '%{http_code}' -X POST -b "$T/cookies" \
	-H "X-Zero-Token: $TOKEN" -H 'Content-Type: application/json' \
	--data '{"skills":["from thread two"]}' "$BASE/api/workspace/app" \
	>"$T/c2.status" 2>&1 &
p2=$!
set +e
wait "$p1"; r1=$?
wait "$p2"; r2=$?
set -e
s1=$(cat "$T/c1.status"); s2=$(cat "$T/c2.status")
if [ "$r1" -eq 0 ] && [ "$r2" -eq 0 ] && [ "$s1" = 200 ] && [ "$s2" = 200 ]; then
	pass "concurrent requests both 200"
else
	fail "concurrent requests both 200" "rc $r1/$r2 status $s1/$s2"
fi
if grep -Fq 'from thread one' "$T/config.yaml" && grep -Fq 'from thread two' "$T/config.yaml"; then
	pass "concurrent changes both in the file"
else
	fail "concurrent changes both in the file" "$(cat "$T/config.yaml")"
fi
if "$T/poc39" check "$T/config.yaml" >/dev/null 2>&1; then
	pass "file loads after concurrent writes"
else
	fail "file loads after concurrent writes" "$("$T/poc39" check "$T/config.yaml" 2>&1)"
fi

# Findings probe: what does a yaml.Node round trip actually do?
cat > "$T/probe.yaml" <<'EOF'
# probe config

current: app      # inline note

workspaces:

    app:
        directories: [ /srv/app, /srv/other ]
        models: ["github_copilot/*"]
        model: 'github_copilot/gpt-4o'   # quoted default
        tools: [ default ]
EOF
"$T/poc39" roundtrip "$T/probe.yaml" >"$T/probe-after.yaml"
echo "INFO probe before:"; sed 's/^/  | /' "$T/probe.yaml"
echo "INFO probe after:"; sed 's/^/  | /' "$T/probe-after.yaml"
diff -u "$T/probe.yaml" "$T/probe-after.yaml" >"$T/probe-diff" || true
echo "INFO probe diff:"; sed 's/^/  | /' "$T/probe-diff"

echo "fails: $fails"
[ "$fails" -eq 0 ]
