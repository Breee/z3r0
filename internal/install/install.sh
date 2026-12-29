#!/bin/sh
# zero install: one OpenShell daemon (openshelld, ADR 0094) serves every selected
# sandbox runtime, under a service user (`zero` unless --user names another); the
# login user only gets the mTLS client cert (F09, F15). Idempotent. Run as root.
# $3 is a space-separated list of sandbox runtimes (ADR 0061): podman, docker-rootless,
# docker, vm; empty keeps /var/lib/zero/runtimes (first installs pass the detected
# safe runtimes from install.go). $4 is the name of the system user, empty for
# the recorded one or `zero`. $5 is `on` or `off` for the identity part
# (ADR 0068), empty keeps what /var/lib/zero/identity/on records.
set -eu
LU="$1"; EXE="${2:-}"
# OpenShell is the host's (ADR 0073): install.go resolved and checked these.
CLI="${ZERO_CLI:?run through: sudo zero install}"
DAEMON="${ZERO_DAEMON:?run through: sudo zero install}"
DPORT=17670
DUNIT=openshelld.service
DNAME=openshell
OSV="${ZERO_OPENSHELL_VERSION:-}"
RTS_IN="${3:-}"
USER_IN="${4:-}"
RT_FILE=/var/lib/zero/runtimes
UFILE=/var/lib/zero/user
ID_DIR=/var/lib/zero/identity
SPIRE_PORT=17680
# SPIRE is the host's (ADR 0073): install.go resolves it from /etc/zero/setup.yaml.
SPIRE_SERVER="${ZERO_SPIRE_SERVER:-}"
SPIRE_AGENT="${ZERO_SPIRE_AGENT:-}"
TD="${ZERO_TRUST_DOMAIN:-}"
# External SPIRE server (#223): zero runs no server and no local CAs; the agents
# join ZERO_SPIRE_ADDR with the given bundle and x509pop certificate and key.
EXT=0; [ "${ZERO_SPIRE_EXTERNAL:-}" != 1 ] || EXT=1
IDENT=${5:-}
if [ -z "$IDENT" ]; then IDENT=off; [ ! -f "$ID_DIR/on" ] || IDENT=on; fi
DOWN=
OK=
GLIST=

# Markers for the progress screen: `::step` starts a step, `::done` ends the
# setup with a plain summary. install.go turns them into the screen; without a
# terminal they read like the other lines.
step() { printf '::step %s\n' "$*"; }
# The plain name of a sandbox driver, for the steps and the summary.
rt_name() {
  case $1 in
    podman) echo Podman;;
    docker-rootless) echo "Docker (without administrator rights)";;
    docker) echo "the system Docker";;
    vm) echo "MicroVM";;
  esac
}

# The file holds the name of the user install made, and is the marker for it.
REC=
[ -f "$UFILE" ] && REC=$(cat "$UFILE")
OU=${USER_IN:-${REC:-zero}}
# The name this script makes a user with: the same rule as install.go, so a
# name that reaches useradd, a unit or a path is plain.
case $OU in
  ''|*[!a-z0-9_-]*)
    echo "zero install: \"$OU\" is not a usable user name (a-z, 0-9, _ and -): sudo zero install --user NAME" >&2
    exit 1;;
esac
if [ -n "$USER_IN" ] && [ -n "$REC" ] && [ "$USER_IN" != "$REC" ]; then
  echo "zero install: the system user is $REC; to change it remove that user first (sudo loginctl disable-linger $REC; sudo userdel -r $REC; sudo rm $UFILE), then run this again" >&2
  exit 1
fi

# A user that zero install did not create is not ours to take over.
if id "$OU" >/dev/null 2>&1 && [ "$REC" != "$OU" ]; then
  echo "zero install: a user named $OU already exists and was not made by zero install; choose another name: sudo zero install --user NAME" >&2
  exit 1
fi

# Sandbox service names: validate a list and add each name once.
add() {
  case $1 in
    podman|docker-rootless|docker|vm) ;;
    *) echo "zero install: unknown sandbox service $1; choose: sudo zero install --podman, --docker-rootless, --docker or --vm" >&2; exit 1;;
  esac
  case " $RTS " in *" $1 "*) ;; *) RTS="${RTS:+$RTS }$1";; esac
}
RTS=
for rt in $RTS_IN; do add "$rt"; done
if [ -z "$RTS" ]; then
  if [ -f "$RT_FILE" ]; then
    for rt in $(cat "$RT_FILE"); do add "$rt"; done
  elif command -v podman >/dev/null 2>&1; then
    add podman
  fi
fi
# Before anything changes: no driver, no sandbox service, nothing to stop or start.
if [ -z "$RTS" ]; then
  echo "zero install: no sandbox service found; install podman, rootless Docker or KVM support, or choose one: sudo zero install --podman, --docker-rootless or --vm" >&2
  exit 1
fi

trap 'rc=$?; if [ $rc -ne 0 ]; then echo "zero install: setup did not finish; fix the line above, then run: sudo zero install" >&2; [ -z "$DOWN" ] || echo "zero install: stopped sandbox services stay down until it succeeds: $DOWN" >&2; fi' EXIT
# ctrl+c on zero's screen sends INT and TERM to this group: end through the
# EXIT trap so the failure message and the stopped gateways are printed.
trap 'exit 130' INT
trap 'exit 143' TERM
cd /

step "Checking this computer"
# uidmap-setuid-begin
# Rootless podman maps UIDs with newuidmap/newgidmap, which must be setuid root
# (ADR 0042). Some packagers, uniget included, drop the bit; set it again.
ensure_uidmap_setuid() {
  for b in newuidmap newgidmap; do
    p=$(command -v "$b") || return 0
    if [ ! -u "$p" ]; then
      chmod u+s "$p"
      echo "zero install: set the setuid bit on $p (rootless podman needs it)" >&2
    fi
  done
}
# uidmap-setuid-end
[ "$(uname -m)" = x86_64 ] || { echo "zero install: only x86_64 is pinned" >&2; exit 1; }
for b in newuidmap newgidmap systemctl curl; do
  command -v "$b" >/dev/null || { echo "zero install: missing $b (Debian/Ubuntu: apt install uidmap curl)" >&2; exit 1; }
done
case " $RTS " in *" podman "*) ensure_uidmap_setuid;; esac
for rt in $RTS; do
  case $rt in
    podman) NEED=podman; HINT="Debian/Ubuntu: apt install podman uidmap passt curl";;
    docker-rootless) NEED="dockerd-rootless.sh rootlesskit"; HINT="https://docs.docker.com/engine/security/rootless/";;
    docker) NEED=docker; HINT="https://docs.docker.com/engine/install/";;
    vm) NEED="mke2fs debugfs"; HINT="Debian/Ubuntu: apt install e2fsprogs";;
  esac
  for b in $NEED; do
    command -v "$b" >/dev/null || { echo "zero install: missing $b ($HINT)" >&2; exit 1; }
  done
done
case " $RTS " in
  *" vm "*)
    [ -c /dev/kvm ] && getent group kvm >/dev/null || { echo "zero install: MicroVM needs KVM (/dev/kvm and group kvm); enable KVM or choose a container driver" >&2; exit 1; }
    ;;
esac
case " $RTS " in
  *" docker "*)
    [ -S /var/run/docker.sock ] && getent group docker >/dev/null || { echo "zero install: no Docker daemon at /var/run/docker.sock with group docker; install Docker or choose another tool: sudo zero install --podman" >&2; exit 1; }
    cat >&2 <<WARN
zero install: WARNING: the system Docker runs as root; the user $OU gets its socket and can control this whole computer.
  podman or rootless Docker is safer: sudo zero install --podman, or sudo zero install --docker-rootless
WARN
    ;;
esac

# An old gateway may hold a port even after its unit is gone. Say so before
# changing anything; install never kills a process or deletes an old user.
if id openshell >/dev/null 2>&1; then
  echo "zero install: the old user openshell is no longer used; stop and remove it with: sudo systemctl stop user@\$(id -u openshell).service && sudo loginctl disable-linger openshell && sudo userdel -r openshell" >&2
fi

# 1. OpenShell is the host's (ADR 0073). Old links are diagnosed by install.go
#    before this script; a file someone else put there stays.

if [ "$IDENT" = on ]; then
  [ "$EXT" = 1 ] || command -v openssl >/dev/null || { echo "zero install: missing openssl (Debian/Ubuntu: apt install openssl)" >&2; exit 1; }
  [ -n "$SPIRE_AGENT" ] && { [ "$EXT" = 1 ] || [ -n "$SPIRE_SERVER" ]; } || { echo "zero install: SPIRE is not configured; set identity.spire_server and identity.spire_agent in /etc/zero/setup.yaml, then run: sudo zero install --identity" >&2; exit 1; }
  [ -n "$TD" ] || { echo "zero install: the identity trust domain is not set; run through: sudo zero install" >&2; exit 1; }
fi

# 2. dedicated user with subuids, lingering user manager
step "Creating a service user for zero (keeps sandboxes out of your files)"
if ! id "$OU" >/dev/null 2>&1; then
  useradd -m -s /usr/sbin/nologin "$OU"
  mkdir -p /var/lib/zero
  printf '%s\n' "$OU" > "$UFILE"
fi
grep -q "^$OU:" /etc/subuid || usermod --add-subuids 200000-265535 "$OU"
grep -q "^$OU:" /etc/subgid || usermod --add-subgids 200000-265535 "$OU"
loginctl enable-linger "$OU"
OUID=$(id -u "$OU"); OH=$(getent passwd "$OU" | cut -d: -f6); LH=$(getent passwd "$LU" | cut -d: -f6)

# A runtime that is about to be removed must not hold sandboxes: removing its
# driver strands them (C62). Ask as the login user; a daemon that cannot answer
# holds nothing we can strand.
for rt in podman docker-rootless docker vm; do
  case " $RTS " in *" $rt "*) continue;; esac
  if boxes=$(sudo -u "$LU" "$CLI" --gateway "$DNAME" sandbox list 2>/dev/null); then
    boxes=$(printf '%s\n' "$boxes" | tail -n +2)  # the first line is the header
    if [ -n "$boxes" ]; then
      echo "zero install: the runtime $rt still holds sandboxes; remove them first: zero rm in each workspace (zero ls shows them), then run: sudo zero install" >&2
      exit 1
    fi
  fi
done

chmod 700 "$OH"
as() { sudo -u "$OU" env HOME="$OH" XDG_RUNTIME_DIR="/run/user/$OUID" XDG_CONFIG_HOME="$OH/.config" "$@"; }
# put VAR FILE: stdin becomes FILE of the gateway's user; VAR=1 when it changed
put() { new=$(cat); [ "$(as cat "$2" 2>/dev/null)" = "$new" ] || { printf '%s\n' "$new" | as tee "$2" >/dev/null; eval "$1=1"; }; }
# A stopped gateway stops with its unit; keep the list for the failure message.
down() { as systemctl --user disable --now "$1" 2>/dev/null || true; DOWN="${DOWN:+$DOWN }$1"; }

# Tools no longer chosen: their sandbox-side service stops before any config changes.
step "Updating what was set up before"
case " $RTS " in
  *" docker-rootless "*) ;;
  *)
    if as systemctl --user is-enabled -q zero-docker.service 2>/dev/null || as systemctl --user is-active -q zero-docker.service 2>/dev/null; then
      down zero-docker.service
      echo "zero install: docker-rootless no longer set up; zero-docker.service stopped; to use it again: sudo zero install --docker-rootless" >&2
    fi
    ;;
esac
# Only rootful docker puts the gateway's user into group docker; the user
# manager has to start again to pick a change up.
want_docker=no; case " $RTS " in *" docker "*) want_docker=yes;; esac
INGRP=no; id -nG "$OU" | tr ' ' '\n' | grep -qx docker && INGRP=yes
if [ "$want_docker" = yes ] && [ "$INGRP" = no ]; then
  down "$DUNIT"
  usermod -aG docker "$OU"; systemctl restart "user@$OUID.service"
  echo "zero install: user $OU added to group docker for the system Docker sandbox service" >&2
elif [ "$want_docker" = no ] && [ "$INGRP" = yes ]; then
  down "$DUNIT"
  gpasswd -d "$OU" docker >/dev/null; systemctl restart "user@$OUID.service"
  echo "zero install: user $OU removed from group docker; the system Docker sandbox service is no longer set up" >&2
fi
# KVM grants only the MicroVM service access to the hardware virtualisation
# device. Like group docker, a change needs a fresh service-user manager.
want_kvm=no; case " $RTS " in *" vm "*) want_kvm=yes;; esac
INGRP=no; id -nG "$OU" | tr ' ' '\n' | grep -qx kvm && INGRP=yes
if [ "$want_kvm" = yes ] && [ "$INGRP" = no ]; then
  down "$DUNIT"
  usermod -aG kvm "$OU"; systemctl restart "user@$OUID.service"
  echo "zero install: user $OU added to group kvm for the MicroVM sandbox service" >&2
elif [ "$want_kvm" = no ] && [ "$INGRP" = yes ]; then
  down "$DUNIT"
  gpasswd -d "$OU" kvm >/dev/null; systemctl restart "user@$OUID.service"
  echo "zero install: user $OU removed from group kvm; the MicroVM sandbox service is no longer set up" >&2
fi
i=0; while [ ! -S "/run/user/$OUID/bus" ] && [ $i -lt 20 ]; do sleep 0.5; i=$((i+1)); done

# The one OpenShell daemon (ADR 0094): a user unit of the service user, with
# the packaged base config and a drop-in that enables the selected runtimes.
# The daemon is restarted only when something changed (C62).
daemon() {
  d_state=$OH/.local/state/openshell
  d_drop=$OH/.config/openshell/gateway.d/10-zero.toml
  d_changed=0
  as mkdir -p "$OH/.config/openshell/gateway.d" "$OH/.config/systemd/user" "$d_state"
  # The daemon serves every selected runtime (ADR 0094). The packaged base config
  # carries the [openshell.drivers.*] tables; the daemon detects the drivers it
  # has compiled in, so the drop-in only holds zero's gateway settings. There is
  # no per-runtime driver list in this config (PoC 55, pocs/55-openshelld/README.md).
  # zero hands each sandbox its read-only input as a bind mount, sent with
  # --driver-config-json. The daemon refuses that unless the podman driver
  # allows driver config (allow_driver_config) and resource admission is off
  # for that driver (resource_admission.enabled = false): admission would need a
  # trusted label resolver, which zero does not run (ADR 0094). The setting is
  # per driver, so the other runtimes keep their own admission defaults.
  PODMAN_CFG=
  case " $RTS " in *" podman "*) PODMAN_CFG='
[openshell.drivers.podman]
allow_driver_config = true

[openshell.drivers.podman.resource_admission]
enabled = false';; esac
  put d_changed "$d_drop" <<TOML
# zero install (ADR 0094): gateway settings for the one OpenShell daemon.
[openshell]
version = 2

[openshell.gateway]
policy_validation_failure_mode = "fail_closed"
$PODMAN_CFG
TOML
# zero install (ADR 0094): gateway settings for the one OpenShell daemon.
[openshell]
version = 2

[openshell.gateway]
policy_validation_failure_mode = "fail_closed"

[openshell.drivers.podman]
allow_driver_config = true

[openshell.drivers.podman.resource_admission]
enabled = false
TOML
  put d_changed "$OH/.config/systemd/user/$DUNIT" <<UNIT
[Unit]
Description=OpenShell daemon (zero, ADR 0094)
Documentation=https://github.com/ai-openshell/desktop

[Service]
Environment=XDG_STATE_HOME=%h/.local/state
Environment=OPENSHELL_SERVER_PORT=$DPORT
Environment=OPENSHELL_TELEMETRY_ENABLED=false
ExecStartPre=$DAEMON config preflight --config /etc/openshell/gateway.toml --config-dir %h/.config/openshell/gateway.d
ExecStart=$DAEMON --config /etc/openshell/gateway.toml --config-dir %h/.config/openshell/gateway.d
Restart=on-failure
RestartSec=5s
UMask=0077

[Install]
WantedBy=default.target
UNIT
  as systemctl --user daemon-reload
  as systemctl --user enable "$DUNIT"
  if [ "$d_changed" = 1 ] || ! as systemctl --user is-active -q "$DUNIT"; then
    echo "zero install: restarting the OpenShell daemon; sandboxes on it restart with it" >&2
    as systemctl --user restart "$DUNIT"
  else
    echo "zero install: OpenShell daemon unchanged, still running" >&2
  fi
  i=0; until [ -r "$d_state/tls/client/tls.key" ] && as systemctl --user is-active -q "$DUNIT"; do
    i=$((i+1)); [ $i -lt 30 ] || { echo "zero install: the OpenShell daemon did not start; check: journalctl --user -u $DUNIT, then run: sudo zero install" >&2; exit 1; }; sleep 1
  done
}

# 3. container tool. podman: allowed base systems, user socket. docker-rootless: a daemon
# of this user. docker: the system daemon, nothing to start.
as mkdir -p "$OH/.config/containers" "$OH/.config/systemd/user" "$OH/.config/openshell"
# staging for input directories: written by the login user, read by the gateway user
install -d -m 0755 /var/lib/zero
install -d -o "$LU" -g "$(id -gn "$OU")" -m 0750 /var/lib/zero/input
for rt in $RTS; do
  step "Setting up $(rt_name "$rt")"
  case $rt in
    podman)
      as tee "$OH/.config/containers/policy.json" >/dev/null <<'JSON'
{
  "default": [{"type": "reject"}],
  "transports": {
    "docker": {
      "ghcr.io/nvidia": [{"type": "insecureAcceptAnything"}],
      "ghcr.io/anomalyco": [{"type": "insecureAcceptAnything"}],
      "ghcr.io/uniget-org": [{"type": "insecureAcceptAnything"}],
      "ghcr.io/breee/z3r0-dev": [{"type": "insecureAcceptAnything"}],
      "nvcr.io": [{"type": "insecureAcceptAnything"}],
      "quay.io/ai-openshell": [{"type": "insecureAcceptAnything"}],
      "docker.io/library": [{"type": "insecureAcceptAnything"}]
    },
    "containers-storage": {"": [{"type": "insecureAcceptAnything"}]},
    "docker-archive": {"": [{"type": "insecureAcceptAnything"}]},
    "oci-archive": {"": [{"type": "insecureAcceptAnything"}]}
  }
}
JSON
      # A podman that is not from a distribution package brings no units;
      # these are the ones podman's packages ship.
      if ! as systemctl --user cat podman.socket >/dev/null 2>&1; then
        PU=0
        put PU "$OH/.config/systemd/user/podman.socket" <<UNIT
[Unit]
Description=Podman API Socket
Documentation=man:podman-system-service(1)

[Socket]
ListenStream=%t/podman/podman.sock
SocketMode=0660

[Install]
WantedBy=sockets.target
UNIT
        put PU "$OH/.config/systemd/user/podman.service" <<UNIT
[Unit]
Description=Podman API Service
Requires=podman.socket
After=podman.socket
Documentation=man:podman-system-service(1)
StartLimitIntervalSec=0

[Service]
Delegate=true
Type=exec
KillMode=process
ExecStart=$(command -v podman) system service

[Install]
WantedBy=default.target
UNIT
        as systemctl --user daemon-reload
      fi
      # Podman must find the helpers that came with it before any older ones
      # of the distribution (caveat C65).
      PC=0
      put PC "$OH/.config/containers/containers.conf" <<CONF
[engine]
helper_binaries_dir = ["$(dirname "$(command -v podman)")", "/usr/local/libexec/podman", "/usr/libexec/podman", "/usr/lib/podman"]
CONF
      # The podman gateway is a client of podman.service: take it down first,
      # so a restart of the runtime does not kill it mid-operation. It is not
      # active afterwards, so gateway() starts it again.
      [ "$PC" = 0 ] || { down "$DUNIT"; as systemctl --user stop podman.service || true; }
      # A socket that hit its start limit while the bit was missing stays failed.
      as systemctl --user reset-failed podman.socket podman.service 2>/dev/null || true
      as systemctl --user enable --now podman.socket
      ;;
    docker-rootless)
      # as Docker's dockerd-rootless-setuptool.sh writes it
      DK=0; put DK "$OH/.config/systemd/user/zero-docker.service" <<UNIT
[Unit]
Description=Docker, rootless (zero)
Requires=dbus.socket

[Service]
Environment=PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
ExecStart=$(command -v dockerd-rootless.sh)
ExecReload=/bin/kill -s HUP \$MAINPID
TimeoutSec=0
RestartSec=2
Restart=always
StartLimitBurst=3
StartLimitInterval=60s
LimitNOFILE=infinity
LimitNPROC=infinity
LimitCORE=infinity
TasksMax=infinity
Delegate=yes
Type=notify
NotifyAccess=all
KillMode=mixed

[Install]
WantedBy=default.target
UNIT
      as systemctl --user daemon-reload
      as systemctl --user enable zero-docker.service
      if [ $DK = 1 ] || ! as systemctl --user is-active -q zero-docker.service; then
        as systemctl --user restart zero-docker.service
      fi
      i=0; until [ -S "/run/user/$OUID/docker.sock" ]; do
        i=$((i+1)); [ $i -lt 60 ] || { echo "zero install: rootless Docker did not start; its log: journalctl --user-unit zero-docker as $OU; then run: sudo zero install" >&2; exit 1; }; sleep 1
      done
      ;;
    docker) ;;
    vm) ;;
  esac
done
# 3b. identity part (ADR 0068, PoC 40): two local CAs, one SPIRE agent per
# sandbox service under the service user. The trust root signs the server's CA,
# so the agents know it before the server ever ran; the node CA signs the
# agents' certificates, so a sandbox identity can never attest as an agent.
id_sock() { echo "$OH/.local/state/zero-identity/$1/sock/agent.sock"; }
id_ca() {
  [ -f "$ID_DIR/$1.key" ] || openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3650 -subj "/CN=$2" \
    -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign,cRLSign" \
    -keyout "$ID_DIR/$1.key" -out "$ID_DIR/$1.crt" 2>/dev/null
}
if [ "$IDENT" = on ]; then
  step "Setting up sandbox identities"
  install -d -m 0755 "$ID_DIR"
  if [ "$EXT" = 1 ]; then
    install -m 644 "$ZERO_SPIRE_BUNDLE" "$ID_DIR/root.crt"
  else
    ( umask 077; id_ca root "zero trust root"; id_ca node "zero node CA" )
    chmod 644 "$ID_DIR/root.crt" "$ID_DIR/node.crt"
  fi
  SRV_HOST=127.0.0.1; SRV_PORT=$SPIRE_PORT
  if [ "$EXT" = 1 ]; then SRV_HOST=${ZERO_SPIRE_ADDR%:*}; SRV_PORT=${ZERO_SPIRE_ADDR##*:}; fi
  for rt in $RTS; do
    [ "$rt" != vm ] || continue # Docker workload attestation cannot attest a VM.
    a_dir="$OH/.config/zero-identity/$rt"; a_state="$OH/.local/state/zero-identity/$rt"
    a_unit="zero-identity-agent-$rt.service"
    as mkdir -p "$a_dir" "$a_state/data" "$a_state/sock"
    if [ "$EXT" = 1 ]; then
      install -m 644 "$ZERO_SPIRE_CERT" "$ID_DIR/agent-$rt.crt"
      install -o "$OU" -g "$OU" -m 600 "$ZERO_SPIRE_KEY" "$a_dir/agent.key"
    elif [ ! -f "$ID_DIR/agent-$rt.crt" ]; then
      T=$(mktemp -d)
      ( umask 077
        openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -subj "/CN=zero-agent-$rt" -keyout "$T/key" -out "$T/csr" 2>/dev/null
        printf 'keyUsage=critical,digitalSignature\nextendedKeyUsage=clientAuth\n' > "$T/ext"
        openssl x509 -req -in "$T/csr" -CA "$ID_DIR/node.crt" -CAkey "$ID_DIR/node.key" -CAcreateserial -days 3650 -extfile "$T/ext" -out "$ID_DIR/agent-$rt.crt" 2>/dev/null )
      install -o "$OU" -g "$OU" -m 600 "$T/key" "$a_dir/agent.key"
      rm -rf "$T"
      chmod 644 "$ID_DIR/agent-$rt.crt"
    fi
    install -o "$OU" -g "$OU" -m 644 "$ID_DIR/agent-$rt.crt" "$a_dir/agent.crt"
    install -o "$OU" -g "$OU" -m 644 "$ID_DIR/root.crt" "$a_dir/root.crt"
    a_changed=0
    put a_changed "$a_dir/agent.conf" <<CONF
agent {
    data_dir = "$a_state/data"
    log_level = "INFO"
    server_address = "$SRV_HOST"
    server_port = "$SRV_PORT"
    socket_path = "$(id_sock "$rt")"
    trust_domain = "$TD"
    trust_bundle_path = "$a_dir/root.crt"
    retry_bootstrap = true
}
plugins {
    NodeAttestor "x509pop" { plugin_data { private_key_path = "$a_dir/agent.key", certificate_path = "$a_dir/agent.crt" } }
    KeyManager "disk" { plugin_data { directory = "$a_state/data" } }
    WorkloadAttestor "docker" { plugin_data { docker_socket_path = "unix://$sock" } }
}
CONF
    a_after="default.target $DUNIT"
    put a_changed "$OH/.config/systemd/user/$a_unit" <<UNIT
[Unit]
Description=Sandbox identities for $rt (SPIRE agent, zero)
After=$a_after

[Service]
ExecStart=$SPIRE_AGENT run -config $a_dir/agent.conf
Restart=on-failure
RestartSec=5s
UMask=0022

[Install]
WantedBy=default.target
UNIT
    as systemctl --user daemon-reload
    as systemctl --user enable "$a_unit"
    if [ "$a_changed" = 1 ] || ! as systemctl --user is-active -q "$a_unit"; then as systemctl --user restart "$a_unit"; fi
  done
  : > "$ID_DIR/on"
else
  for rt in podman docker-rootless docker vm; do
    as systemctl --user disable --now "zero-identity-agent-$rt.service" 2>/dev/null || true
  done
  rm -f "$ID_DIR/on"
fi
step "Starting the OpenShell daemon for $RTS"
daemon

# 4. login user: one registration for the one daemon, client cert only.
step "Giving your login access to the sandbox services"
S="$OH/.local/state/openshell/tls"
M="$LH/.config/openshell/gateways/$DNAME/mtls"
# The certificates first: `gateway add --local` needs them (PoC 47).
sudo -u "$LU" mkdir -p -m 700 "$M"
install -o "$LU" -g "$LU" -m 600 "$S/ca.crt" "$M/ca.crt"
install -o "$LU" -g "$LU" -m 600 "$S/client/tls.crt" "$M/tls.crt"
install -o "$LU" -g "$LU" -m 600 "$S/client/tls.key" "$M/tls.key"
[ -f "$LH/.config/openshell/gateways/$DNAME/metadata.json" ] ||
  sudo -u "$LU" env OPENSHELL_LOCAL_TLS_DIR="$S" "$CLI" gateway add --local --name "$DNAME" "https://127.0.0.1:$DPORT" >/dev/null
sudo -u "$LU" "$CLI" gateway select "$DNAME" >/dev/null
i=0; until sudo -u "$LU" "$CLI" --gateway "$DNAME" gateway info >/dev/null 2>&1; do
  i=$((i+1)); [ $i -lt 30 ] || { as journalctl --user -u "$DUNIT" -n 5 --no-pager -o cat 2>/dev/null | cut -c1-300 >&2 || true; echo "zero install: the OpenShell daemon does not answer; its last lines are above; check: zero doctor, then run: sudo zero install" >&2; exit 1; }; sleep 1
done
OK="$RTS"
GLIST=$DNAME

# 5. zero-cp, the zero service (push gate, access upkeep), as a user unit of the login user
step "Starting zero's helper that checks pushes and renews access"
if [ -n "$EXE" ] && [ "$EXE" != /usr/local/bin/zero ]; then
  [ -x "$(dirname "$EXE")/zero-cp" ] || { echo "zero install: zero-cp not found next to $EXE; rebuild it: make install" >&2; exit 1; }
  install -m 755 "$EXE" /usr/local/bin/zero
  install -m 755 "$(dirname "$EXE")/zero-cp" /usr/local/bin/zero-cp
fi
[ -x /usr/local/bin/zero-cp ] || { echo "zero install: /usr/local/bin/zero-cp missing; copy it from the build: sudo install -m 0755 bin/zero-cp /usr/local/bin/zero-cp, then run: sudo zero install" >&2; exit 1; }
LUID=$(id -u "$LU")
sudo -u "$LU" mkdir -p "$LH/.config/systemd/user"
sudo -u "$LU" tee "$LH/.config/systemd/user/zero-cp.service" >/dev/null <<UNIT
[Unit]
Description=zero-cp, the zero service (checks pushes, renews access)

[Service]
ExecStart=/usr/local/bin/zero-cp
Restart=on-failure
RestartSec=5s
# zero-cp parses bytes sent by sandboxes (#100). ProtectKernelModules is not
# possible in a user unit (it needs to drop capabilities).
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=read-only
ReadWritePaths=-%h/.local/state/zero -%h/.config/glab-cli
ProtectKernelTunables=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
RestrictNamespaces=yes
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native

[Install]
WantedBy=default.target
UNIT
if [ -S "/run/user/$LUID/bus" ]; then
  lu() { sudo -u "$LU" env XDG_RUNTIME_DIR="/run/user/$LUID" "$@"; }
  # before #119 the service was `zero serve` in zero.service
  lu systemctl --user disable --now zero.service 2>/dev/null || true
  rm -f "$LH/.config/systemd/user/zero.service"
  # a detached one started by an earlier zero up holds the port
  pkill -u "$LU" -f '^[^ ]*zero serve$' 2>/dev/null || true
  pkill -u "$LU" -f '^[^ ]*zero-cp$' 2>/dev/null || true
  lu systemctl --user daemon-reload
  lu systemctl --user enable zero-cp.service
  lu systemctl --user restart zero-cp.service
else
  echo "zero install: no user session bus for $LU; zero up will start zero-cp"
fi
# 5b. identity part: the SPIRE server is a unit of the login user; zero
# registers each sandbox through its socket. External: no unit (#223).
S_DIR="$LH/.local/state/zero/identity"
if [ "$IDENT" = on ] && [ "$EXT" = 1 ]; then
  if [ -f "$LH/.config/systemd/user/zero-identity.service" ]; then
    [ ! -S "/run/user/$LUID/bus" ] || lu systemctl --user disable --now zero-identity.service 2>/dev/null || true
    rm -f "$LH/.config/systemd/user/zero-identity.service"
  fi
  echo "zero install: sandbox identities on (external SPIRE at $ZERO_SPIRE_ADDR, trust domain $TD)"
elif [ "$IDENT" = on ]; then
  sudo -u "$LU" mkdir -p -m 700 "$LH/.local/state/zero" "$S_DIR"
  install -o "$LU" -g "$LU" -m 600 "$ID_DIR/root.key" "$S_DIR/root.key"
  for f in root.crt node.crt; do install -o "$LU" -g "$LU" -m 644 "$ID_DIR/$f" "$S_DIR/$f"; done
  for rt in $RTS; do install -o "$LU" -g "$LU" -m 644 "$ID_DIR/agent-$rt.crt" "$S_DIR/agent-$rt.crt"; done
  sudo -u "$LU" tee "$S_DIR/server.conf" >/dev/null <<CONF
server {
    bind_address = "127.0.0.1"
    bind_port = "$SPIRE_PORT"
    socket_path = "$S_DIR/api.sock"
    trust_domain = "$TD"
    data_dir = "$S_DIR/data"
    log_level = "INFO"
    jwt_issuer = "zero-spire"
    agent_ttl = "1h"
    default_jwt_svid_ttl = "5m"
}
plugins {
    DataStore "sql" { plugin_data { database_type = "sqlite3", connection_string = "$S_DIR/data/datastore.sqlite3" } }
    NodeAttestor "x509pop" { plugin_data { ca_bundle_path = "$S_DIR/node.crt" } }
    KeyManager "disk" { plugin_data { keys_path = "$S_DIR/data/keys.json" } }
    UpstreamAuthority "disk" { plugin_data { cert_file_path = "$S_DIR/root.crt", key_file_path = "$S_DIR/root.key" } }
}
CONF
  sudo -u "$LU" mkdir -p -m 700 "$S_DIR/data"
  sudo -u "$LU" tee "$LH/.config/systemd/user/zero-identity.service" >/dev/null <<UNIT
[Unit]
Description=Sandbox identities (SPIRE server, zero)

[Service]
ExecStart=$SPIRE_SERVER run -config $S_DIR/server.conf
Restart=on-failure
RestartSec=5s
UMask=0077

[Install]
WantedBy=default.target
UNIT
  if [ -S "/run/user/$LUID/bus" ]; then
    lu systemctl --user daemon-reload
    lu systemctl --user enable zero-identity.service
    lu systemctl --user restart zero-identity.service
    i=0; until sudo -u "$LU" "$SPIRE_SERVER" healthcheck -socketPath "$S_DIR/api.sock" >/dev/null 2>&1; do
      i=$((i+1)); [ $i -lt 30 ] || { echo "zero install: the identity service did not start; check: journalctl --user -u zero-identity, then run: sudo zero install" >&2; exit 1; }; sleep 1
    done
  else
    echo "zero install: no user session bus for $LU; start the identity service after login: systemctl --user enable --now zero-identity"
  fi
  echo "zero install: sandbox identities on (SPIRE, trust domain $TD)"
elif [ -f "$LH/.config/systemd/user/zero-identity.service" ]; then
  [ ! -S "/run/user/$LUID/bus" ] || lu systemctl --user disable --now zero-identity.service 2>/dev/null || true
  rm -f "$LH/.config/systemd/user/zero-identity.service"
  echo "zero install: sandbox identities off"
fi
# Only a daemon that answered is recorded.
: > "$RT_FILE"
for rt in $OK; do echo "$rt" >> "$RT_FILE"; done
for d in /usr/local/lib/zero/openshell-*; do
  [ -d "$d" ] && echo "zero install: $d is no longer used (OpenShell is now the host's); remove it: sudo rm -rf $d"
done
echo "zero install: done (OpenShell daemon $DNAME on 127.0.0.1:$DPORT for $OU, OpenShell $OSV). Next: zero doctor"
# The screen ends on this: what was set up, in plain words.
names=
for rt in $RTS; do names="${names:+$names and }$(rt_name "$rt")"; done
printf '::done zero is set up. Sandboxes run in %s.\n' "$names"
