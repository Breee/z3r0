#!/bin/sh
# zero install: one sandbox service per selected driver, under a service user
# (`zero` unless --user names another); the login user only gets the mTLS
# client cert (F09, F15). Idempotent. Run as root.
# $3 is a space-separated list of sandbox services (ADR 0061): podman, docker-rootless,
# docker, vm; empty keeps /var/lib/zero/runtimes (first installs pass the detected
# safe runtimes from install.go). $4 is the name of the system user, empty for
# the recorded one or `zero`. $5 is `on` or `off` for the identity part
# (ADR 0068), empty keeps what /var/lib/zero/identity/on records.
set -eu
LU="$1"; EXE="${2:-}"
# OpenShell is the host's (ADR 0073): install.go resolved and checked these.
CLI="${ZERO_CLI:?run through: sudo zero install}"
GW="${ZERO_GATEWAY:?run through: sudo zero install}"
DRV="${ZERO_DRIVER_DIR:?run through: sudo zero install}"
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

# The fixed table (ADR 0061): name, port, unit, config, state, driver, socket,
# dependency unit (- for none), PrivateTmp. Each gateway has its own port,
# config, state and TLS dir; only the podman paths are the ones from before.
runtime_fields() {
  case $1 in
    podman)
      echo "openshell 17670 openshell-gateway.service $OH/.config/openshell/gateway.toml openshell/gateway podman /run/user/$OUID/podman/podman.sock podman.socket true";;
    docker-rootless)
      echo "openshell-docker 17672 openshell-gateway-docker.service $OH/.config/openshell/docker/gateway.toml openshell-docker docker /run/user/$OUID/docker.sock zero-docker.service false";;
    docker)
      echo "openshell-docker-root 17673 openshell-gateway-docker-root.service $OH/.config/openshell/docker-root/gateway.toml openshell-docker-root docker /var/run/docker.sock - true";;
    vm)
      echo "openshell-vm 17671 openshell-gateway-vm.service $OH/.config/openshell/gateway-vm.toml openshell-vm vm - - true";;
  esac
}

# rt_fields RT puts that row in name, port, unit, cfg, state, drv, sock, dep
# and ptmp. It reads them; `set --` would clobber the script's parameters.
rt_fields() {
  read -r name port unit cfg state drv sock dep ptmp <<EOF
$(runtime_fields "$1")
EOF
}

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

# A gateway that is about to be disabled must not hold sandboxes: disabling it
# strands them (C62). Ask as the login user; a gateway that cannot answer is
# already down and holds nothing we can strand.
for rt in podman docker-rootless docker vm; do
  case " $RTS " in *" $rt "*) continue;; esac
  rt_fields "$rt"
  if boxes=$(sudo -u "$LU" "$CLI" --gateway "$name" sandbox list 2>/dev/null); then
    boxes=$(printf '%s\n' "$boxes" | tail -n +2)  # the first line is the header
    if [ -n "$boxes" ]; then
      echo "zero install: the sandbox service $name still holds sandboxes; remove them first: zero -w NAME rm in each workspace (zero ps shows them), then run: sudo zero install" >&2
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

# Tools no longer chosen: stop their sandbox service before any config changes.
step "Updating what was set up before"
for rt in podman docker-rootless docker vm; do
  case " $RTS " in *" $rt "*) continue;; esac
  rt_fields "$rt"
  if as systemctl --user is-enabled -q "$unit" 2>/dev/null || as systemctl --user is-active -q "$unit" 2>/dev/null; then
    down "$unit"
    echo "zero install: $rt no longer set up; sandbox service $name disabled and stopped" >&2
  fi
done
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
  for rt in $RTS; do rt_fields "$rt"; down "$unit"; done
  usermod -aG docker "$OU"; systemctl restart "user@$OUID.service"
  echo "zero install: user $OU added to group docker for the system Docker sandbox service" >&2
elif [ "$want_docker" = no ] && [ "$INGRP" = yes ]; then
  for rt in $RTS; do rt_fields "$rt"; down "$unit"; done
  gpasswd -d "$OU" docker >/dev/null; systemctl restart "user@$OUID.service"
  echo "zero install: user $OU removed from group docker; the system Docker sandbox service is no longer set up" >&2
fi
# KVM grants only the MicroVM service access to the hardware virtualisation
# device. Like group docker, a change needs a fresh service-user manager.
want_kvm=no; case " $RTS " in *" vm "*) want_kvm=yes;; esac
INGRP=no; id -nG "$OU" | tr ' ' '\n' | grep -qx kvm && INGRP=yes
if [ "$want_kvm" = yes ] && [ "$INGRP" = no ]; then
  for rt in $RTS; do rt_fields "$rt"; down "$unit"; done
  usermod -aG kvm "$OU"; systemctl restart "user@$OUID.service"
  echo "zero install: user $OU added to group kvm for the MicroVM sandbox service" >&2
elif [ "$want_kvm" = no ] && [ "$INGRP" = yes ]; then
  for rt in $RTS; do rt_fields "$rt"; down "$unit"; done
  gpasswd -d "$OU" kvm >/dev/null; systemctl restart "user@$OUID.service"
  echo "zero install: user $OU removed from group kvm; the MicroVM sandbox service is no longer set up" >&2
fi
i=0; while [ ! -S "/run/user/$OUID/bus" ] && [ $i -lt 20 ]; do sleep 0.5; i=$((i+1)); done

# Set up one gateway NAME on PORT with its own config, state and TLS dir.
# STATE is the systemd StateDirectory value; its first part is the state home.
# A gateway is restarted at most once, and only when something changed:
# a gateway stopped while it starts its sandboxes leaves them stuck (C62).
gateway() {
  g_name=$1; g_port=$2; g_unit=$3; g_cfg=$4; g_state=$5
  g_drv=$6; g_sock=$7; g_dep=$8; g_ptmp=$9
  g_root=${g_state%%/*}
  g_home="$OH/.local/state/$g_root"
  g_tls="$g_home/tls"
  g_cfg_sys="%h${g_cfg#"$OH"}"
  g_after=default.target; g_req=
  # The podman gateway keeps the state home it always had (no move of its data).
  g_xdg="Environment=XDG_STATE_HOME=%h/.local/state/$g_root"
  [ "$g_name" != openshell ] || g_xdg=
  if [ "$g_dep" != - ]; then g_after="default.target $g_dep"; g_req="Requires=$g_dep"; fi
  as mkdir -p "$(dirname "$g_cfg")" "$g_tls"
  # Fail closed, telemetry off. Bind mounts are on for the read-only input
  # mount (ADR 0039); they need driver config and resource admission off.
  # Identity part (ADR 0068): the supervisor gets the agent's socket.
  g_id=
  [ "$IDENT" != on ] || g_id="
provider_spiffe_workload_api_socket = \"$(id_sock "$g_name")\""
  g_changed=0
  if [ "$g_drv" = vm ]; then
    # The VM driver owns its kernel, resources and networking. Container-only
    # socket, bind-mount and admission keys are not valid in this table.
    put g_changed "$g_cfg" <<TOML
[openshell]
version = 2

[openshell.gateway]
compute_driver = "vm"
driver_dir = "$DRV"
policy_validation_failure_mode = "fail_closed"

[openshell.drivers.vm]
vcpus = 2
mem_mib = 2048
overlay_disk_mib = 4096
TOML
  else
    put g_changed "$g_cfg" <<TOML
[openshell]
version = 2

[openshell.gateway]
compute_driver = "$g_drv"
driver_dir = "$DRV"
policy_validation_failure_mode = "fail_closed"

[openshell.drivers.$g_drv]
socket_path = "$g_sock"
allow_driver_config = true
enable_bind_mounts = true$g_id

[openshell.drivers.$g_drv.resource_admission]
enabled = false
TOML
  fi
  # No PrivateTmp under docker-rootless: a user unit with it cannot reach
  # the rootless Docker socket (C61).
  put g_changed "$OH/.config/systemd/user/$g_unit" <<UNIT
[Unit]
Description=Sandbox service ($g_name, zero)
After=$g_after
$g_req

[Service]
Type=simple
StateDirectory=$g_state
$g_xdg
Environment=OPENSHELL_LOCAL_TLS_DIR=%h/.local/state/$g_root/tls
Environment=OPENSHELL_GATEWAY_CONFIG=$g_cfg_sys
Environment=OPENSHELL_SERVER_PORT=$g_port
Environment=OPENSHELL_TELEMETRY_ENABLED=false
ExecStartPre=$GW config preflight
ExecStartPre=$GW generate-certs --output-dir \${OPENSHELL_LOCAL_TLS_DIR} --server-san host.openshell.internal
ExecStart=$GW
Restart=on-failure
RestartSec=5s
PrivateTmp=$g_ptmp
UMask=0077

[Install]
WantedBy=default.target
UNIT
  as systemctl --user daemon-reload
  as systemctl --user enable "$g_unit"
  if [ "$g_changed" = 1 ] || ! as systemctl --user is-active -q "$g_unit"; then
    echo "zero install: restarting the sandbox service $g_name; sandboxes on it restart with it" >&2
    as systemctl --user restart "$g_unit"
  else
    echo "zero install: sandbox service $g_name unchanged, still running" >&2
  fi
  i=0; until [ -r "$g_tls/client/tls.key" ] && as systemctl --user is-active -q "$g_unit"; do
    i=$((i+1)); [ $i -lt 30 ] || { echo "zero install: sandbox service $g_name did not start; check: journalctl --user -u $g_unit, then run: sudo zero install" >&2; exit 1; }; sleep 1
  done
  # Back up: drop it from the stopped gateways the failure message lists.
  g_rest=; for u in $DOWN; do [ "$u" = "$g_unit" ] || g_rest="${g_rest:+$g_rest }$u"; done
  DOWN=$g_rest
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
      "ghcr.io/berriai": [{"type": "insecureAcceptAnything"}],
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
      [ "$PC" = 0 ] || { down openshell-gateway.service; as systemctl --user stop podman.service || true; }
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
# agents_healthy: every identity agent answers its healthcheck. is-active is not
# enough: a crash-looping unit is active between restarts. The socket sits in the
# service user's home, so root checks it.
agents_healthy() {
  for rt in $RTS; do
    [ "$rt" != vm ] || continue
    rt_fields "$rt"; a_unit="zero-identity-agent-$rt.service"
    i=0; until "$SPIRE_AGENT" healthcheck -socketPath "$(id_sock "$name")" >/dev/null 2>&1; do
      i=$((i+1)); [ $i -lt 30 ] || { as journalctl --user -u "$a_unit" -n 5 --no-pager -o cat 2>/dev/null | cut -c1-300 >&2 || true; echo "zero install: the identity agent $a_unit is not healthy; its last lines are above; check: zero doctor, then run: sudo zero install" >&2; exit 1; }; sleep 1
    done
  done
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
    rt_fields "$rt"
    a_dir="$OH/.config/zero-identity/$name"; a_state="$OH/.local/state/zero-identity/$name"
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
    socket_path = "$(id_sock "$name")"
    trust_domain = "$TD"
    trust_bundle_path = "$a_dir/root.crt"
}
plugins {
    NodeAttestor "x509pop" { plugin_data { private_key_path = "$a_dir/agent.key", certificate_path = "$a_dir/agent.crt" } }
    KeyManager "disk" { plugin_data { directory = "$a_state/data" } }
    WorkloadAttestor "docker" { plugin_data { docker_socket_path = "unix://$sock" } }
}
CONF
    a_after=default.target; [ "$dep" = - ] || a_after="default.target $dep"
    put a_changed "$OH/.config/systemd/user/$a_unit" <<UNIT
[Unit]
Description=Sandbox identities for $name (SPIRE agent, zero)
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
for rt in $RTS; do step "Starting the sandbox service for $(rt_name "$rt")"; gateway $(runtime_fields "$rt"); done

# 4. login user: one registration per gateway, client cert only.
step "Giving your login access to the sandbox services"
first_rt=${RTS%% *}
rt_fields "$first_rt"; FIRST=$name
ACTIVE=openshell
case " $RTS " in *" podman "*) ;; *) ACTIVE=$FIRST;; esac
for rt in $RTS; do
  rt_fields "$rt"
  g_name=$name; g_port=$port; g_unit=$unit; g_state=$state
  S="$OH/.local/state/${g_state%%/*}/tls"
  M="$LH/.config/openshell/gateways/$g_name/mtls"
  # The certificates first: `gateway add --local` needs them (PoC 47). Point
  # its import at this gateway, not the login user's stale local state.
  # It makes the new gateway the active one; the main one is selected again.
  sudo -u "$LU" mkdir -p -m 700 "$M"
  install -o "$LU" -g "$LU" -m 600 "$S/ca.crt" "$M/ca.crt"
  install -o "$LU" -g "$LU" -m 600 "$S/client/tls.crt" "$M/tls.crt"
  install -o "$LU" -g "$LU" -m 600 "$S/client/tls.key" "$M/tls.key"
  [ -f "$LH/.config/openshell/gateways/$g_name/metadata.json" ] ||
    sudo -u "$LU" env OPENSHELL_LOCAL_TLS_DIR="$S" "$CLI" gateway add --local --name "$g_name" "https://127.0.0.1:$g_port" >/dev/null
  sudo -u "$LU" "$CLI" gateway select "$ACTIVE" >/dev/null
  i=0; until sudo -u "$LU" "$CLI" --gateway "$g_name" gateway info >/dev/null 2>&1; do
    i=$((i+1)); [ $i -lt 30 ] || { as journalctl --user -u "$g_unit" -n 5 --no-pager -o cat 2>/dev/null | cut -c1-300 >&2 || true; echo "zero install: the sandbox service $g_name does not answer; its last lines are above; check: zero doctor, then run: sudo zero install" >&2; exit 1; }; sleep 1
  done
  OK="${OK:+$OK }$rt"
  GLIST="${GLIST:+$GLIST, }$g_name"
done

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
# No mount namespace (PrivateTmp, ProtectSystem, ProtectHome, ProtectKernel*,
# ProtectControlGroups): under one, ssh started by zero-cp (upkeep, forge
# tokens) reads /etc/ssh/ssh_config.d as unowned and exits 255 ("Bad owner or
# permissions"), so no sandbox upload or token renewal runs (#402).
NoNewPrivileges=yes
# No RestrictSUIDSGID: rootless podman unpacks image layers in zero-cp's
# children, and a layer with a setgid file (/usr/bin/chage) fails under it
# ("open /usr/bin/chage: operation not permitted", #403). Probe: a cold pull
# and build of ghcr.io/breee/z3r0-dev with the unit's other directives passes
# without it and fails with it.
# No RestrictNamespaces: rootless podman (zero up's build:, image pull, zero
# doctor's podman info) runs as a child of zero-cp and fails under any value,
# even a list of all seven types ("cannot set user namespace"); the sandbox
# gets no namespace from zero-cp, and NoNewPrivileges still applies to it.
# AF_NETLINK: runc and netavark configure a RUN step's network over netlink;
# without it a build step that needs network fails "address family not
# supported by protocol" (#403).
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
RestrictRealtime=yes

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
  agents_healthy
  echo "zero install: sandbox identities on (external SPIRE at $ZERO_SPIRE_ADDR, trust domain $TD)"
elif [ "$IDENT" = on ]; then
  sudo -u "$LU" mkdir -p -m 700 "$LH/.local/state/zero" "$S_DIR"
  install -o "$LU" -g "$LU" -m 600 "$ID_DIR/root.key" "$S_DIR/root.key"
  for f in root.crt node.crt; do install -o "$LU" -g "$LU" -m 644 "$ID_DIR/$f" "$S_DIR/$f"; done
  for rt in $RTS; do [ "$rt" != vm ] || continue; install -o "$LU" -g "$LU" -m 644 "$ID_DIR/agent-$rt.crt" "$S_DIR/agent-$rt.crt"; done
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
    # The agents attest to this server; is-active is not enough (a crash loop
    # is active between restarts). Each must answer its healthcheck (root reads
    # the socket, which sits in the service user's home).
    agents_healthy
  else
    echo "zero install: no user session bus for $LU; start the identity service after login: systemctl --user enable --now zero-identity"
  fi
  echo "zero install: sandbox identities on (SPIRE, trust domain $TD)"
elif [ -f "$LH/.config/systemd/user/zero-identity.service" ]; then
  [ ! -S "/run/user/$LUID/bus" ] || lu systemctl --user disable --now zero-identity.service 2>/dev/null || true
  rm -f "$LH/.config/systemd/user/zero-identity.service"
  echo "zero install: sandbox identities off"
fi
# Only gateways that answered are recorded.
: > "$RT_FILE"
for rt in $OK; do echo "$rt" >> "$RT_FILE"; done
[ -n "$GLIST" ] || GLIST=none
for d in /usr/local/lib/zero/openshell-*; do
  [ -d "$d" ] && echo "zero install: $d is no longer used (OpenShell is now the host's); remove it: sudo rm -rf $d"
done
echo "zero install: done (sandbox services for $OU: $GLIST, OpenShell $OSV). Next: zero doctor"
# The screen ends on this: what was set up, in plain words.
names=
for rt in $RTS; do names="${names:+$names and }$(rt_name "$rt")"; done
printf '::done zero is set up. Sandboxes run in %s.\n' "$names"
