#!/usr/bin/env bash
# PoC 40 (#196): workload identity on one host that survives.
# SPIRE server + agent with x509pop node attestation (certificate made here),
# an OpenShell gateway that hands the agent's socket to each sandbox supervisor,
# one SPIRE entry per sandbox made and removed by this script, and the token
# grant of PoC 09 as the consumer of the identity.
# Usage: [IMAGE=<image with curl>] [OPENSHELL=<openshell 0.1.8 cli>] [KEEP=<dir>] run.sh
set -u
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
HERE=$ROOT/pocs/40-local-workload-identity
IMAGE=${IMAGE:-localhost/z3r0-dev:test}
CLI=${OPENSHELL:-/usr/local/lib/zero/openshell-0.1.8/openshell}
SPIRE_SERVER=ghcr.io/spiffe/spire-server:1.12.4
SPIRE_AGENT=ghcr.io/spiffe/spire-agent:1.12.4
GATEWAY=${GATEWAY_IMAGE:-ghcr.io/nvidia/openshell/gateway:0.1.8}
SUPERVISOR=${SUPERVISOR_IMAGE:-ghcr.io/nvidia/openshell/supervisor:0.1.8}
SOCK=${PODMAN_SOCKET:-$XDG_RUNTIME_DIR/podman/podman.sock}
TD=openshell.local
NET=poc40
PORT=18082
HPORT=18083
AGENT_TTL=${AGENT_TTL:-120}
O="$CLI --gateway poc40 --gateway-endpoint http://127.0.0.1:$PORT"
URL=http://host.openshell.internal:18090
mkdir -p "$HOME/.cache/zero-poc40"
W=$(mktemp -d "$HOME/.cache/zero-poc40/w.XXXXXX")
FAILED=0

pass() { echo "PASS $1"; }
fail() { echo "FAIL $1"; FAILED=1; }
check() { if [ "$2" = "$3" ]; then pass "$1"; else fail "$1 (got $2, want $3)"; fi; }
status() { $O sandbox exec --name "$1" -- curl -s -m 30 -o /dev/null -w '%{http_code}' "${@:2}"; }
srv() { podman exec poc40-spire-server /opt/spire/bin/spire-server "$@" -socketPath /run/spire/server/private/api.sock; }
agent_expiry() { srv agent list | sed -n 's/^Expiration time *: *//p' | head -1; }
wait_for() { for _ in $(seq 60); do "$@" >/dev/null 2>&1 && return 0; sleep 1; done; echo "timeout: $*"; return 1; }

cleanup() {
    kill "${CP:-}" 2>/dev/null
    [ -n "${KEYID:-}" ] && glab api -X DELETE "/user/keys/$KEYID" >/dev/null 2>&1
    [ -n "${PUSHED:-}" ] && git -C "$W/r" push -q "git@${FORGE_HOST:-gitlab.com}:$SIGN_PROJECT.git" ":refs/heads/$BRANCH" 2>/dev/null
    $O sandbox delete id-a id-b >/dev/null 2>&1
    $O provider delete zero-id-poc >/dev/null 2>&1
    if [ -n "${KEEP:-}" ]; then
        mkdir -p "$KEEP"
        for c in poc40-spire-server poc40-spire-agent poc40-gateway; do podman logs "$c" > "$KEEP/$c.log" 2>&1; done
        cp "$W/decisions.jsonl" "$W/sign.out" "$KEEP/" 2>/dev/null
    fi
    podman rm -f poc40-gateway poc40-spire-agent poc40-spire-server >/dev/null 2>&1
    podman network rm "$NET" >/dev/null 2>&1
    podman unshare rm -rf "$W"
}
trap cleanup EXIT

start_agent() {
    podman run -d --name poc40-spire-agent --network "$NET" --pid=host --security-opt label=disable \
        -v "$W/agent.conf:/run/spire/config/agent.conf:ro" -v "$W/pki:/run/spire/pki:ro" \
        -v "$W/agent:/run/spire/agent" -v "$SOCK:/run/podman/podman.sock" \
        "$SPIRE_AGENT" -config /run/spire/config/agent.conf >/dev/null
}

# 1. The node's own certificate: a local CA and one agent certificate.
mkdir -p "$W/pki" "$W/server/data" "$W/server/private" "$W/agent/data" "$W/agent/sockets" "$W/gw"
chmod 0777 "$W/server/data" "$W/server/private" "$W/agent/data" "$W/agent/sockets"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 -subj "/CN=zero node CA" \
    -keyout "$W/pki/ca.key" -out "$W/pki/ca.pem" 2>/dev/null || exit 1
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=zero-agent" \
    -keyout "$W/pki/agent.key" -out "$W/pki/agent.csr" 2>/dev/null || exit 1
printf 'keyUsage=critical,digitalSignature\nextendedKeyUsage=clientAuth\n' > "$W/pki/ext"
openssl x509 -req -in "$W/pki/agent.csr" -CA "$W/pki/ca.pem" -CAkey "$W/pki/ca.key" -CAcreateserial \
    -days 30 -extfile "$W/pki/ext" -out "$W/pki/agent.pem" 2>/dev/null || exit 1
chmod 0644 "$W/pki/agent.key"

# 2. SPIRE server, then the agent with the server's bundle (no insecure bootstrap).
sed "s/AGENT_TTL/${AGENT_TTL}s/; s/TRUST_DOMAIN/$TD/" "$HERE/server.conf" > "$W/server.conf"
sed "s/TRUST_DOMAIN/$TD/" "$HERE/agent.conf" > "$W/agent.conf"
podman network create "$NET" >/dev/null || exit 1
podman run -d --name poc40-spire-server --network "$NET" --network-alias spire-server \
    -v "$W/server.conf:/run/spire/config/server.conf:ro" -v "$W/pki/ca.pem:/run/spire/config/agent-ca.pem:ro" \
    -v "$W/server:/run/spire/server" "$SPIRE_SERVER" -config /run/spire/config/server.conf >/dev/null || exit 1
wait_for srv healthcheck || exit 1
srv bundle show > "$W/pki/bundle.pem" || exit 1
start_agent || exit 1
wait_for test -S "$W/agent/sockets/agent.sock" || exit 1
PARENT=$(srv agent list | sed -n 's/^SPIFFE ID *: *//p' | head -1)
echo "agent: $PARENT"
case $PARENT in spiffe://$TD/spire/agent/x509pop/*) pass "agent attested with its certificate (x509pop), no join token" ;; *) fail "agent id ($PARENT)" ;; esac
EXP0=$(agent_expiry)

# 3. OpenShell gateway that gives each sandbox supervisor the agent's socket.
openssl genpkey -algorithm ed25519 -out "$W/gw/jwt.key" 2>/dev/null
openssl pkey -in "$W/gw/jwt.key" -pubout -out "$W/gw/jwt.pub" 2>/dev/null
openssl rand -hex 8 > "$W/gw/kid"
chmod 0644 "$W/gw/jwt.key"
sed "s|STATE|$W/gw|g; s|NET|$NET|; s|PORT|$PORT|; s|AGENT_SOCKET|$W/agent/sockets/agent.sock|; s|SANDBOX_IMAGE|$IMAGE|; s|SUPERVISOR_IMAGE|$SUPERVISOR|" \
    "$HERE/gateway.toml" > "$W/gw/gateway.toml"
podman run -d --name poc40-gateway --network "$NET" --user 0 --security-opt label=disable \
    -p 127.0.0.1:$PORT:8080 -p 127.0.0.1:$HPORT:8081 -v "$SOCK:/run/podman/podman.sock" \
    -v "$W/agent/sockets:$W/agent/sockets" -v "$W/gw:$W/gw" \
    -e OPENSHELL_GATEWAY_CONFIG="$W/gw/gateway.toml" -e "OPENSHELL_DB_URL=sqlite:$W/gw/gateway.db?mode=rwc" \
    -e OPENSHELL_GATEWAY_SPIFFE_WORKLOAD_API_SOCKET="$W/agent/sockets/agent.sock" \
    -e XDG_DATA_HOME="$W/gw/data" -e HOME="$W/gw" "$GATEWAY" --config "$W/gw/gateway.toml" >/dev/null || exit 1
wait_for curl -sf "http://127.0.0.1:$HPORT/readyz" || exit 1

# 4. The consumer: zero-cp (PoC 09) grants a token for a registered sandbox identity.
go build -o "$W/zero-cp" "$ROOT/pocs/09-zero-cp/zero-cp" || exit 1
srv bundle show -format spiffe > "$W/jwks.json" || exit 1
: > "$W/allow.txt"
ssh-keygen -q -t ed25519 -N "" -C "zero poc40 session key" -f "$W/sign"
"$W/zero-cp" -jwks "$W/jwks.json" -audience zero-cp -allow "$W/allow.txt" -sign-key "$W/sign" -log "$W/decisions.jsonl" &
CP=$!
$O profile import --file "$HERE/profile.yaml" >/dev/null 2>&1
$O provider create --name zero-id-poc --type zero-id-poc --runtime-credentials >/dev/null || exit 1
for n in a b; do
    $O sandbox create --name id-$n --from "$IMAGE" --provider zero-id-poc --detach >/dev/null || exit 1
done
sleep 10

# 5. One entry per sandbox, made by this script (what `zero up` would do).
register() {
    srv entry create -parentID "$PARENT" -spiffeID "spiffe://$TD/openshell/sandbox/$1" -jwtSVIDTTL 60 \
        -selector docker:label:openshell.managed:true -selector "docker:label:openshell.ai/sandbox-id:$1" \
        | sed -n 's/^Entry ID *: *//p'
}
for n in a b; do
    id=$($O sandbox get id-$n --output json | jq -r .id)
    eval "SB_$n=$id; ID_$n=spiffe://$TD/openshell/sandbox/$id"
done
check "sandbox without an entry: no identity, request fails closed" "$(status id-a $URL/protected)" 502
ENTRY_a=$(register "$SB_a")
ENTRY_b=$(register "$SB_b")
printf '%s\n%s\n' "$ID_a" "$ID_b" > "$W/allow.txt"
for S in id-a id-b; do for _ in $(seq 20); do [ "$(status $S "$URL/protected")" = 200 ] && break; sleep 3; done; done
check "sandbox a: token granted for its identity" "$(status id-a $URL/protected)" 200
check "sandbox b: token granted for its identity" "$(status id-b $URL/protected)" 200
for n in a b; do
    eval "want=\$ID_$n"
    if grep -q "allow.*$want" "$W/decisions.jsonl"; then pass "zero-cp saw sandbox $n as $want"; else fail "zero-cp did not see $want"; fi
done
SEEN=$($O sandbox exec --name id-a -- sh -c \
    'env; ls /spiffe-workload-api /run/spire 2>&1; curl -s -m 30 -D- '$URL'/protected; grep -rs zerocp-test /tmp /sandbox /proc/[0-9]*/environ' | grep -c 'zerocp-test\|agent.sock')
check "agent sees neither the token nor the identity socket" "$SEEN" 0

# 5b. Commit signing (only with SIGN_PROJECT=<GitLab project path>): the key stays with zero-cp,
# the sandbox asks for a signature with its granted token, GitLab shows the commit as verified.
if [ -n "$SIGN_PROJECT" ]; then
    EMAIL=$(glab api user | jq -r .commit_email)
    PID=$(glab api "projects/$(printf %s "$SIGN_PROJECT" | sed 's|/|%2F|g')" | jq -r .id)
    BRANCH=zero/poc40-sign-$$
    KEYID=$(glab api -X POST /user/keys -f "title=zero poc40 $ID_a" -f "key=$(cat "$W/sign.pub")" \
        -f usage_type=signing -f "expires_at=$(date -d '+2 days' +%F)" | jq -r .id)
    $O sandbox exec --name id-a -- sh -c '
        printf "#!/bin/sh\nfor f; do :; done\nexec curl -s -f -m 30 --data-binary @\"\$f\" -o \"\$f.sig\" %s/sign\n" "$3" > /tmp/zsign
        chmod +x /tmp/zsign; rm -rf /tmp/r /tmp/own /tmp/own.pub; git init -q /tmp/r; cd /tmp/r || exit 1
        git config user.name "zero agent"; git config user.email "$2"; git config gpg.format ssh
        git config user.signingkey "key::$1"; git config gpg.ssh.program /tmp/zsign
        git commit -q -S --allow-empty -m "poc40: signed through zero-cp" 2>&1
        ssh-keygen -q -t ed25519 -N "" -f /tmp/own
        git -c gpg.ssh.program=ssh-keygen -c user.signingkey=/tmp/own.pub commit -q -S --allow-empty -m "poc40: signed with a key the agent made" 2>&1
        git bundle create -q /tmp/r.bundle HEAD 2>&1; echo; base64 -w0 /tmp/r.bundle' sh "$(cat "$W/sign.pub")" "$EMAIL" "$URL" > "$W/sign.out" 2>&1
    tail -1 "$W/sign.out" | base64 -d > "$W/r.bundle" 2>/dev/null
    git init -q "$W/r" && git -C "$W/r" fetch -q "$W/r.bundle" HEAD 2>/dev/null
    C2=$(git -C "$W/r" rev-parse -q --verify FETCH_HEAD); C1=$(git -C "$W/r" rev-parse -q --verify FETCH_HEAD~1)
    if [ -n "$C1" ]; then pass "sandbox made a commit signed through zero-cp ($C1)"; else fail "no signed commit: $(head -c 300 "$W/sign.out")"; fi
    printf '%s namespaces="git" %s\n' "$EMAIL" "$(cat "$W/sign.pub")" > "$W/signers"
    if git -C "$W/r" -c gpg.ssh.allowedSignersFile="$W/signers" verify-commit "$C1" 2>/dev/null; then pass "git verifies the commit with the session key"; else fail "git does not verify $C1"; fi
    if git -C "$W/r" -c gpg.ssh.allowedSignersFile="$W/signers" verify-commit "$C2" 2>/dev/null; then fail "commit signed by the agent's own key verifies"; else pass "git refuses the commit signed with the agent's own key"; fi
    SUM=$(git -C "$W/r" cat-file commit "$C1" | sed '/^gpgsig /,/^ -----END/d' | sha256sum | cut -d' ' -f1)
    if grep -q "allow.*sign: payload sha256 $SUM.*$ID_a\|$ID_a.*sign: payload sha256 $SUM" "$W/decisions.jsonl"; then pass "zero-cp log: this commit was signed for $ID_a"; else fail "zero-cp log has no signing record of $SUM for $ID_a"; fi
    check "signature without a granted token is refused" "$(curl -s -o /dev/null -w '%{http_code}' -m 10 --data-binary x http://127.0.0.1:18090/sign)" 401
    FOUND=$(sed -n 3p "$W/sign" | $O sandbox exec --name id-a -- sh -c 'read -r l; grep -rsF "$l" /tmp /sandbox /proc/[0-9]*/environ | wc -l' | tail -1)
    check "signing key is in no file and no environment of the sandbox" "$FOUND" 0
    git -C "$W/r" push -q -o ci.skip "git@${FORGE_HOST:-gitlab.com}:$SIGN_PROJECT.git" "$C2:refs/heads/$BRANCH" 2>/dev/null && PUSHED=1
    sigstate() { glab api "projects/$PID/repository/commits/$1/signature" 2>/dev/null | jq -r '.verification_status // "none"'; }
    for i in 1 2 3 4 5 6; do S1=$(sigstate "$C1"); [ "$S1" = verified ] && break; sleep 5; done
    check "GitLab: commit signed through zero-cp" "$S1" verified
    S2=$(sigstate "$C2")
    case $S2 in verified) fail "GitLab verifies the agent's own key" ;; *) pass "GitLab: commit signed with the agent's own key is not verified ($S2)" ;; esac
    glab api -X DELETE "/user/keys/$KEYID" >/dev/null 2>&1 && KEYID=
    sleep 5
    check "GitLab: still verified after the session key is deleted" "$(sigstate "$C1")" verified
fi

# 6. Survives the agent SVID lifetime (the demo's join-token agent did not, MG11).
echo "waiting $((AGENT_TTL + 40)) s: longer than the agent SVID lifetime of $AGENT_TTL s"
sleep $((AGENT_TTL + 40))
EXP1=$(agent_expiry)
if [ -n "$EXP1" ] && [ "$EXP0" != "$EXP1" ]; then pass "agent SVID renewed ($EXP0 -> $EXP1)"; else fail "agent SVID not renewed ($EXP0 -> $EXP1)"; fi
check "agent container still running" "$(podman inspect -f '{{.State.Running}}' poc40-spire-agent)" true
check "after the agent SVID lifetime: token still granted" "$(status id-a $URL/protected)" 200

# 7. Survives an agent restart (key on disk) and the loss of the agent's data (attests again).
podman restart poc40-spire-agent >/dev/null
wait_for test -S "$W/agent/sockets/agent.sock"; sleep 10
check "after agent restart: token still granted" "$(status id-a $URL/protected)" 200
podman rm -f poc40-spire-agent >/dev/null
podman unshare rm -rf "$W/agent/data"; mkdir -p "$W/agent/data"; chmod 0777 "$W/agent/data"
rm -f "$W/agent/sockets/agent.sock"
start_agent
wait_for test -S "$W/agent/sockets/agent.sock"; sleep 10
check "agent data lost: attests again with the same certificate, same id" "$(srv agent list | sed -n 's/^SPIFFE ID *: *//p' | head -1)" "$PARENT"
check "after re-attestation: token still granted" "$(status id-a $URL/protected)" 200

# 8. A node without the certificate cannot become an agent.
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 -subj "/CN=zero-agent" \
    -addext keyUsage=critical,digitalSignature -keyout "$W/pki/rogue.key" -out "$W/pki/rogue.pem" 2>/dev/null
chmod 0644 "$W/pki/rogue.key"
mkdir -p "$W/rogue/data" "$W/rogue/sockets"; chmod 0777 "$W/rogue/data" "$W/rogue/sockets"
sed 's/agent\.key/rogue.key/; s/agent\.pem/rogue.pem/' "$W/agent.conf" > "$W/rogue.conf"
ROGUE=$(podman run --rm --name poc40-rogue --network "$NET" -v "$W/rogue.conf:/run/spire/config/agent.conf:ro" \
    -v "$W/pki:/run/spire/pki:ro" -v "$W/rogue:/run/spire/agent" "$SPIRE_AGENT" -config /run/spire/config/agent.conf 2>&1 | tail -3)
check "agents known to the server" "$(srv agent count | grep -o '[0-9]*' | head -1)" 1
case $ROGUE in *"certificate verification failed"*|*"PermissionDenied"*|*"failed to attest"*|*"unknown authority"*) pass "certificate from another CA: attestation refused" ;; *) fail "rogue agent: $ROGUE" ;; esac

# 9. Removing the entry ends the identity (what `zero rm` would do).
srv entry delete -entryID "$ENTRY_a" >/dev/null
echo "waiting 75 s: longer than the JWT lifetime of 60 s"
sleep 75
check "entry of a removed: no identity, request fails closed" "$(status id-a $URL/protected)" 502
check "sandbox b is not affected" "$(status id-b $URL/protected)" 200
check "entries left" "$(srv entry show | grep -c '^Entry ID')" 1

echo "--- decision log (last 6)"
tail -6 "$W/decisions.jsonl"
exit $FAILED
