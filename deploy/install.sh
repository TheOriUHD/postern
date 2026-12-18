#!/bin/sh
# shellcheck shell=dash
#
# Postern Hub installer: a short wizard that installs a Hub on a Linux machine.
#
#   curl -fsSL https://updates.posternmail.app/install | sudo sh
#
# To read it before you run it:
#
#   curl -fsSLo install.sh https://updates.posternmail.app/install
#   less install.sh
#   sudo sh install.sh
#
# Without questions (every answer has a flag, see --help):
#
#   curl -fsSL https://updates.posternmail.app/install | sudo sh -s -- \
#     --docker --access domain --domain mail.example.com --yes
#
# Later:  ... | sudo sh -s -- --update      ... | sudo sh -s -- --uninstall
#
# What it does: downloads the Hub from the Postern update feed (POSTERN_UPDATE_FEED), checks
# its Ed25519 signature (docs/dev/UPDATES.md), and runs it with Docker Compose in /opt/postern
# or as the systemd service postern-hub. Depending on how people reach the Hub it also sets
# up Caddy, Tailscale serve or a Cloudflare Tunnel. Every command it runs is logged to
# /var/log/postern-install.log. Your data is never deleted, not even by --uninstall.
#
# Everything below only defines functions; nothing runs until the last line, so a partly
# downloaded script does nothing.

set -eu

FEED="${POSTERN_UPDATE_FEED:-https://updates.posternmail.app}"
DOCS="https://docs.posternmail.app"
DOWNLOADS="https://posternmail.app/download/"
# Commands the installer prints say sudo only where there is one: a Proxmox or LXC container
# logged in as root usually has none, and "sudo sh" fails there.
SUDO="sudo "
command -v sudo >/dev/null 2>&1 || SUDO=""
INSTALL_CMD="curl -fsSL https://updates.posternmail.app/install | ${SUDO}sh"

# The update signing key (docs/dev/UPDATES.md, deploy/updates/update-signing.pub), as the
# SubjectPublicKeyInfo openssl reads: the raw key B1UalMWy...NVpM= behind the Ed25519 prefix.
PUBKEY_PEM="-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAB1UalMWyB2gDdPELJLKxRioCWRKE8eopiGxyT+VNVpM=
-----END PUBLIC KEY-----"
SIG_PREFIX="postern-update:v1"

BIN=/usr/local/bin/postern-hub
UNIT_DIR=/etc/systemd/system
CONF_DIR=/etc/postern
ENV_FILE=$CONF_DIR/hub.env
STATE_FILE=$CONF_DIR/install.conf
DATA_DIR=/var/lib/postern
KEY_FILE=/var/lib/postern-key/hub.key
USER_NAME=postern
CADDY_SITE=/etc/caddy/postern.caddy
LOG=/var/log/postern-install.log

# Answers. Flags set them; the wizard asks for the ones that are still empty.
METHOD=""        # docker | native
ACCESS=""        # lan | domain | proxy | tailscale | cloudflare
ADDRESS=""       # lan: name or IP address
DOMAIN=""        # domain, proxy, cloudflare: host name
EMAIL=""         # domain: ACME account email (optional)
PROXY_WHERE=""   # proxy: here | elsewhere
TUNNEL_TOKEN="${POSTERN_TUNNEL_TOKEN:-}"
PORT=""
DIR=""
CHANNEL=""
VERSION=""
YES=0
ACTION=install   # install | update | uninstall

# Found out about the machine.
ARCH=""
OS_NAME=""
PKG=""
HAVE_SYSTEMD=0
DOCKER_STATE=""  # ok | stopped | nocompose | missing
TS_STATE=""      # ok | loggedout | missing
TS_NAME=""
INTERACTIVE=0
FANCY=0
TMP=""
EXISTING=""      # docker | native | "" (an installed Hub)
EXISTING_VERSION=""
LEGACY_UNIT=""   # the unit of a Hub from before the rename (mailclient-hub.service)
LEGACY_ENV=""
LEGACY_VERSION=""

# What the download step found.
NEW_VERSION=""
IMAGE_TAG=""
OPENSSL_OK=0
VERIFIED=""      # signature | sha512

# ─────────────────────────────────────────────────────────────── output

C_B="" C_D="" C_A="" C_G="" C_Y="" C_R="" C_0="" OK_MARK="ok" BAD_MARK="failed" ARROW=">"

setup_output() {
  if [ "$YES" -eq 0 ] && (: </dev/tty) 2>/dev/null; then INTERACTIVE=1; fi
  if [ -t 1 ] && [ "${TERM:-dumb}" != dumb ] && [ -z "${NO_COLOR:-}" ]; then
    FANCY=1
    C_B=$(printf '\033[1m') C_D=$(printf '\033[2m') C_A=$(printf '\033[36m')
    C_G=$(printf '\033[32m') C_Y=$(printf '\033[33m') C_R=$(printf '\033[31m') C_0=$(printf '\033[0m')
  fi
  case "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" in
    *UTF-8* | *utf8* | *UTF8* | *utf-8*) OK_MARK="✓" BAD_MARK="✗" ARROW="›" ;;
  esac
}

say() { printf '%s\n' "$*"; }
note() { printf '%s%s%s\n' "$C_D" "$*" "$C_0"; }
warn() { printf '%swarning:%s %s\n' "$C_Y" "$C_0" "$*" >&2; }
die() {
  printf '\n%serror:%s %s\n' "$C_R" "$C_0" "$*" >&2
  exit 1
}

STEPS="Machine Access Options Review Install Finish"

# header N: the step bar, with step N (1-6) highlighted. Clears the screen in a terminal.
header() {
  local n=$1 i=0 s line=""
  if [ "$FANCY" -eq 1 ] && [ "$INTERACTIVE" -eq 1 ] && [ "$n" -le 4 ]; then printf '\033[H\033[2J'; fi
  for s in $STEPS; do
    i=$((i + 1))
    [ -n "$line" ] && line="$line $C_D$ARROW$C_0 "
    if [ "$i" -eq "$n" ]; then
      line="$line$C_B$C_A$s$C_0"
    elif [ "$i" -lt "$n" ]; then
      line="$line$s"
    else
      line="$line$C_D$s$C_0"
    fi
  done
  printf '\n%sPostern Hub setup%s   %s\n\n' "$C_B" "$C_0" "$line"
}

# ask VAR "Question" "default": one line from the terminal.
ask() {
  local var=$1 q=$2 def=${3:-} ans
  if [ -n "$def" ]; then printf '%s %s[%s]%s: ' "$q" "$C_D" "$def" "$C_0"; else printf '%s: ' "$q"; fi
  IFS= read -r ans </dev/tty || die "no answer (the terminal closed)"
  [ -n "$ans" ] || ans=$def
  eval "$var=\$ans"
}

# ask_secret VAR "Question": like ask, without echo.
ask_secret() {
  local var=$1 q=$2 ans
  printf '%s: ' "$q"
  stty -echo 2>/dev/null </dev/tty || true
  IFS= read -r ans </dev/tty || ans=""
  stty echo 2>/dev/null </dev/tty || true
  printf '\n'
  eval "$var=\$ans"
}

# confirm "Question" y|n: yes or no, default given.
confirm() {
  local q=$1 def=$2 ans hint="[Y/n]"
  [ "$def" = n ] && hint="[y/N]"
  while :; do
    printf '%s %s%s%s ' "$q" "$C_D" "$hint" "$C_0"
    IFS= read -r ans </dev/tty || die "no answer (the terminal closed)"
    [ -n "$ans" ] || ans=$def
    case "$ans" in
      y | Y | yes | Yes) return 0 ;;
      n | N | no | No) return 1 ;;
    esac
  done
}

# choose VAR DEFAULT "value|Label|Description" ...: a numbered list; Enter takes DEFAULT.
choose() {
  local var=$1 def=$2 i=0 defn=1 opt val label desc ans
  shift 2
  for opt in "$@"; do
    i=$((i + 1))
    val=${opt%%|*} label=${opt#*|} desc=${label#*|} label=${label%%|*}
    [ "$val" = "$def" ] && defn=$i
    printf '  %s%d)%s %s%s%s\n' "$C_A" "$i" "$C_0" "$C_B" "$label" "$C_0"
    [ -n "$desc" ] && printf '     %s%s%s\n' "$C_D" "$desc" "$C_0"
  done
  while :; do
    printf '\nChoice %s[%d]%s: ' "$C_D" "$defn" "$C_0"
    IFS= read -r ans </dev/tty || die "no answer (the terminal closed)"
    [ -n "$ans" ] || ans=$defn
    case "$ans" in *[!0-9]* | "") continue ;; esac
    if [ "$ans" -ge 1 ] && [ "$ans" -le "$i" ]; then break; fi
  done
  i=0
  for opt in "$@"; do
    i=$((i + 1))
    if [ "$i" -eq "$ans" ]; then
      eval "$var=\${opt%%|*}"
      return
    fi
  done
}

# step "What happens" command...: runs the command with its output in the log and shows a line.
# Stops the installer when it fails; try_step only returns the failure.
STEP_SOFT=0
try_step() {
  local rc
  STEP_SOFT=1
  set +e
  step "$@"
  rc=$?
  set -e
  STEP_SOFT=0
  return $rc
}
step() {
  local title=$1 rc
  shift
  # In a terminal the line shows while the step runs, and is overwritten with the result.
  [ "$FANCY" -eq 1 ] && printf '  %s…%s %s' "$C_D" "$C_0" "$title"
  printf '\n== %s\n' "$title" >>"$LOG"
  set +e
  (
    set -e
    "$@"
  ) >>"$LOG" 2>&1 </dev/null
  rc=$?
  set -e
  if [ "$rc" -eq 0 ]; then
    printf '%s  %s%s%s %s\n' "$([ "$FANCY" -eq 1 ] && printf '\r')" "$C_G" "$OK_MARK" "$C_0" "$title"
    return 0
  fi
  printf '%s  %s%s%s %s\n' "$([ "$FANCY" -eq 1 ] && printf '\r')" "$C_R" "$BAD_MARK" "$C_0" "$title"
  [ "$STEP_SOFT" -eq 1 ] && return 1
  printf '\n'
  tail -n 15 "$LOG" | sed 's/^/    /' >&2
  die "$title did not work. The full log is in $LOG."
}

# ─────────────────────────────────────────────────────────────── small helpers

valid_host() { printf '%s' "$1" | grep -Eq '^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$'; }
valid_email() { printf '%s' "$1" | grep -Eq '^[^[:space:]@"]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$'; }
valid_port() { case "$1" in "" | *[!0-9]*) return 1 ;; esac && [ "$1" -ge 1 ] && [ "$1" -le 65535 ]; }

# strip_url "https://Mail.Example.com/" -> mail.example.com
strip_url() { printf '%s' "$1" | sed -e 's|^[A-Za-z]*://||' -e 's|/.*$||' | tr '[:upper:]' '[:lower:]'; }

lan_ip() {
  local ip=""
  if command -v ip >/dev/null 2>&1; then
    ip=$(ip -4 route get 1.1.1.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -n 1)
  fi
  [ -n "$ip" ] || ip=$(hostname -I 2>/dev/null | awk '{print $1}')
  printf '%s' "${ip:-127.0.0.1}"
}

port_busy() {
  if command -v ss >/dev/null 2>&1; then
    ss -Hltn "sport = :$1" 2>/dev/null | grep -q .
  else
    return 1
  fi
}

# set_env FILE KEY VALUE: KEY=VALUE in an env file, in place of the first (maybe commented)
# KEY= line; other active KEY= lines are dropped. unset_env comments it out.
set_env() {
  local f=$1 k=$2 v=$3
  [ -f "$f" ] || : >"$f"
  awk -v k="$k" -v v="$v" '
    BEGIN { done = 0 }
    $0 ~ "^#?[[:space:]]*" k "=" {
      if (!done) { print k "=" v; done = 1 }
      else if ($0 ~ "^#") print
      next
    }
    { print }
    END { if (!done) print k "=" v }
  ' "$f" >"$f.tmp" && cat "$f.tmp" >"$f" && rm -f "$f.tmp"
}
unset_env() {
  local f=$1 k=$2
  [ -f "$f" ] || return 0
  sed "s/^$k=/#$k=/" "$f" >"$f.tmp" && cat "$f.tmp" >"$f" && rm -f "$f.tmp"
}
get_env() { [ -f "$1" ] && sed -n "s/^$2=//p" "$1" | tail -n 1 || true; }

pkg_install() {
  case "$PKG" in
    apt)
      export DEBIAN_FRONTEND=noninteractive
      apt-get update -qq
      apt-get install -y -qq "$@"
      ;;
    dnf) dnf install -y -q "$@" ;;
    yum) yum install -y -q "$@" ;;
    *) echo "no apt-get, dnf or yum here: install $* yourself" && return 1 ;;
  esac
}

fetch() { curl -fsSL --retry 3 --connect-timeout 20 -o "$2" "$1"; }

# ─────────────────────────────────────────────────────────────── the machine

detect() {
  case "$(uname -s)" in
    Linux) ;;
    Darwin) die "this installer is for Linux servers. A Mac sleeps and needs a signed-in user for Docker Desktop, so it is a poor home for a Hub. To try Postern on a Mac, use the desktop app with its built-in Hub, or run the Docker Compose file by hand: $DOCS/setup/" ;;
    *) die "this installer is for Linux (found $(uname -s))" ;;
  esac
  [ "$(id -u)" -eq 0 ] || die "run it as root: $INSTALL_CMD"
  case "$(uname -m)" in
    x86_64 | amd64) ARCH=amd64 ;;
    aarch64 | arm64) ARCH=arm64 ;;
    armv7l | armv6l | armhf) die "this is a 32-bit ARM system. Postern needs 64-bit: on a Raspberry Pi, install Raspberry Pi OS (64-bit)." ;;
    *) die "unsupported processor: $(uname -m) (supported: x86_64 and aarch64)" ;;
  esac
  if [ -r /etc/os-release ]; then
    # shellcheck disable=SC1091
    OS_NAME=$(. /etc/os-release && printf '%s' "${PRETTY_NAME:-$NAME}")
  fi
  OS_NAME=${OS_NAME:-Linux}
  if command -v apt-get >/dev/null 2>&1; then PKG=apt
  elif command -v dnf >/dev/null 2>&1; then PKG=dnf
  elif command -v yum >/dev/null 2>&1; then PKG=yum
  fi
  [ -d /run/systemd/system ] && HAVE_SYSTEMD=1
  command -v curl >/dev/null 2>&1 || die "curl is needed (it fetched this script, so this is unusual)"
  command -v tar >/dev/null 2>&1 || die "tar is needed: install it and run again"
  detect_docker
  detect_tailscale
  detect_existing
  # An old unit wins over files of an unfinished move (no state file yet).
  if [ ! -f "$STATE_FILE" ]; then
    detect_legacy
    [ -z "$LEGACY_UNIT" ] || EXISTING=""
  fi
}

detect_docker() {
  if ! command -v docker >/dev/null 2>&1; then DOCKER_STATE=missing
  elif ! docker info >/dev/null 2>&1; then DOCKER_STATE=stopped
  elif ! docker compose version >/dev/null 2>&1; then DOCKER_STATE=nocompose
  else DOCKER_STATE=ok
  fi
}

detect_tailscale() {
  TS_NAME=""
  if ! command -v tailscale >/dev/null 2>&1; then TS_STATE=missing; return; fi
  if tailscale status >/dev/null 2>&1; then
    TS_STATE=ok
    TS_NAME=$(tailscale status --json 2>/dev/null | tr -d '\n' |
      sed -n 's/.*"Self"[[:space:]]*:[[:space:]]*{[^}]*"DNSName"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | sed 's/\.$//')
  else
    TS_STATE=loggedout
  fi
}

detect_existing() {
  local m=""
  [ -f "$STATE_FILE" ] && m=$(get_env "$STATE_FILE" METHOD)
  if [ -z "$m" ]; then
    if [ -f "${DIR:-/opt/postern}/compose.yaml" ] && [ -f "${DIR:-/opt/postern}/.env" ]; then m=docker
    elif [ -x "$BIN" ] || [ -f "$UNIT_DIR/postern-hub.service" ]; then m=native
    fi
  fi
  EXISTING=$m
  [ -n "$m" ] || return 0
  # Earlier answers are the defaults for this run.
  if [ -f "$STATE_FILE" ]; then
    [ -n "$ACCESS" ] || ACCESS=$(get_env "$STATE_FILE" ACCESS)
    [ -n "$DOMAIN" ] || DOMAIN=$(get_env "$STATE_FILE" DOMAIN)
    [ -n "$ADDRESS" ] || ADDRESS=$(get_env "$STATE_FILE" ADDRESS)
    [ -n "$PORT" ] || PORT=$(get_env "$STATE_FILE" PORT)
    [ -n "$DIR" ] || DIR=$(get_env "$STATE_FILE" DIR)
    [ -n "$CHANNEL" ] || CHANNEL=$(get_env "$STATE_FILE" CHANNEL)
    [ -n "$PROXY_WHERE" ] || PROXY_WHERE=$(get_env "$STATE_FILE" PROXY_WHERE)
    [ -n "$EMAIL" ] || EMAIL=$(get_env "$STATE_FILE" EMAIL)
  fi
  DIR=${DIR:-/opt/postern}
  if [ "$m" = docker ]; then
    EXISTING_VERSION=$(get_env "$DIR/.env" POSTERN_VERSION)
    # "latest" says nothing about the version, and the updater moves it: ask the running Hub.
    if [ "$EXISTING_VERSION" = latest ]; then
      EXISTING_VERSION=$( (cd "$DIR" && docker compose exec -T hub postern-hub version) 2>/dev/null |
        grep -Eo '[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*' | head -n 1 || true)
    fi
  elif [ -x "$BIN" ]; then
    EXISTING_VERSION=$("$BIN" version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*' | head -n 1 || true)
  fi
}

# detect_legacy finds a Hub installed before the rename: mailclient-hub.service, its binary,
# /etc/mailclient/hub.env with MC_* names. do_migrate moves it to the current layout.
detect_legacy() {
  local f bin
  for f in "$UNIT_DIR/mailclient-hub.service" /lib/systemd/system/mailclient-hub.service /usr/lib/systemd/system/mailclient-hub.service; do
    if [ -f "$f" ]; then LEGACY_UNIT=$f; break; fi
  done
  [ -n "$LEGACY_UNIT" ] || return 0
  LEGACY_ENV=$(sed -n 's/^EnvironmentFile=-\{0,1\}//p' "$LEGACY_UNIT" | tail -n 1)
  LEGACY_ENV=${LEGACY_ENV:-/etc/mailclient/hub.env}
  bin=$(legacy_bin)
  [ -x "$bin" ] && LEGACY_VERSION=$("$bin" version 2>/dev/null | grep -Eo '[0-9]+\.[0-9]+\.[0-9]+[0-9A-Za-z.+-]*' | head -n 1 || true)
  return 0
}

legacy_bin() { sed -n 's/^ExecStart=\([^ ]*\).*/\1/p' "$LEGACY_UNIT" | head -n 1; }
legacy_name() { local n=${LEGACY_UNIT##*/}; printf '%s' "${n%.service}"; }

# legacy_setting NAME DEFAULT: the old Hub's setting NAME (DATA_DIR, KEY_FILE, LISTEN), as the
# Hub read it: POSTERN_ before MC_, the env file before the unit's Environment= lines.
legacy_setting() {
  local v="" k
  for k in "POSTERN_$1" "MC_$1"; do
    [ -n "$v" ] || v=$(get_env "$LEGACY_ENV" "$k")
  done
  for k in "POSTERN_$1" "MC_$1"; do
    [ -n "$v" ] || v=$(sed -n "s/^Environment=\"\{0,1\}$k=\([^\"]*\)\"\{0,1\}\$/\1/p" "$LEGACY_UNIT" | tail -n 1)
  done
  printf '%s' "${v:-$2}"
}

mem_mb() { awk '/^MemTotal:/ { printf "%d", $2 / 1024 }' /proc/meminfo 2>/dev/null || echo 0; }
disk_free_gb() {
  local d=/var/lib
  df -Pk "$d" 2>/dev/null | awk 'NR == 2 { printf "%d", $4 / 1048576 }'
}

# ─────────────────────────────────────────────────────────────── the wizard

wizard_machine() {
  local mem disk docker_line ts_line
  header 1
  mem=$(mem_mb)
  disk=$(disk_free_gb)
  case "$DOCKER_STATE" in
    ok) docker_line="$(docker version --format '{{.Server.Version}}' 2>/dev/null || echo installed), with Compose" ;;
    stopped) docker_line="installed, not running (it will be started)" ;;
    nocompose) docker_line="installed, without the Compose plugin (it will be added)" ;;
    missing) docker_line="not installed (it can be installed for you)" ;;
  esac
  case "$TS_STATE" in
    ok) ts_line="signed in${TS_NAME:+ as $TS_NAME}" ;;
    loggedout) ts_line="installed, not signed in" ;;
    missing) ts_line="not installed" ;;
  esac
  say "${C_B}This machine${C_0}"
  printf '  %-11s %s, %s\n' "System" "$OS_NAME" "$ARCH"
  printf '  %-11s %s MB memory, %s GB free in /var/lib\n' "Size" "$mem" "${disk:-?}"
  printf '  %-11s %s\n' "Docker" "$docker_line"
  printf '  %-11s %s\n' "Tailscale" "$ts_line"
  printf '  %-11s %s\n' "systemd" "$([ "$HAVE_SYSTEMD" -eq 1 ] && echo running || echo "not running")"
  [ "$mem" -gt 0 ] && [ "$mem" -lt 900 ] && warn "less than 1 GB of memory: the native service uses less than Docker."
  [ -n "$disk" ] && [ "$disk" -lt 2 ] && warn "less than 2 GB free: the Hub keeps a copy of your mail and its backups."
  if [ -n "$EXISTING" ]; then
    say ""
    say "A Postern Hub is already installed here (${EXISTING_VERSION:-unknown version}, $([ "$EXISTING" = docker ] && echo Docker || echo "systemd service")). Its data stays."
  fi
  [ -n "$METHOD" ] && return 0
  if [ -n "$EXISTING" ]; then METHOD=$EXISTING; return 0; fi
  say ""
  say "${C_B}How should the Hub run?${C_0}"
  choose METHOD "$(default_method)" \
    "docker|Docker (recommended)|In a container. Updates arrive as new images. Docker is installed for you if it is missing." \
    "native|Native service|A single program and a systemd service, no Docker. Lighter on small machines."
}

default_method() {
  if [ "$DOCKER_STATE" = ok ] || [ "$HAVE_SYSTEMD" -eq 0 ]; then echo docker
  elif [ "$(mem_mb)" -gt 0 ] && [ "$(mem_mb)" -lt 900 ]; then echo native
  else echo docker
  fi
}

wizard_access() {
  local def=${ACCESS:-tailscale}
  header 2
  if [ -z "$ACCESS" ] || [ -n "$EXISTING" ]; then
    say "${C_B}How will you and your devices reach the Hub?${C_0}"
    say ""
    choose ACCESS "$def" \
      "lan|This machine's address on your network|No domain needed. Only at home, plain HTTP: no passkeys, no Google sign-in." \
      "domain|A domain with HTTPS (Caddy)|For a server on the internet. The domain must point here; ports 80 and 443 must be open. Caddy gets the certificate." \
      "proxy|Behind my own reverse proxy|You already run nginx, Caddy, Traefik or similar. You get the settings to add there." \
      "tailscale|Only on Tailscale (recommended)|Private to your own devices, HTTPS included, works away from home. Needs a free Tailscale account." \
      "cloudflare|Cloudflare Tunnel|A public address on your domain at Cloudflare, no open ports. Cloudflare sees the traffic."
    say ""
  fi
  case "$ACCESS" in
    lan)
      [ -n "$ADDRESS" ] || ADDRESS=$(lan_ip)
      note "Devices on your network open the Hub at this address. A name your router knows (like hub.lan) works too."
      while :; do
        ask ADDRESS "Address of this machine" "$ADDRESS"
        valid_host "$ADDRESS" && break
        warn "that is not a host name or an IP address"
      done
      ;;
    domain | proxy | cloudflare)
      case "$ACCESS" in
        domain) note "The domain must already point at this machine (a DNS A or AAAA record)." ;;
        proxy) note "The address people type, for example mail.example.com. Your proxy serves it with HTTPS." ;;
        cloudflare) note "The public host name on your Cloudflare domain, for example mail.example.com." ;;
      esac
      while :; do
        ask DOMAIN "Domain" "$DOMAIN"
        DOMAIN=$(strip_url "$DOMAIN")
        valid_host "$DOMAIN" && case "$DOMAIN" in *.*) break ;; esac
        warn "enter a full host name like mail.example.com"
      done
      if [ "$ACCESS" = domain ]; then
        note "Let's Encrypt writes to this address if a certificate has trouble. Leave it empty to skip."
        while :; do
          ask EMAIL "Email for certificate notices (optional)" "$EMAIL"
          [ -z "$EMAIL" ] && break
          valid_email "$EMAIL" && break
          warn "that does not look like an email address"
        done
      fi
      if [ "$ACCESS" = proxy ]; then
        say ""
        say "${C_B}Where does the proxy run?${C_0}"
        choose PROXY_WHERE "${PROXY_WHERE:-here}" \
          "here|On this machine|The Hub only listens on 127.0.0.1." \
          "elsewhere|On another machine|The Hub listens on the network, so the proxy can reach it."
      fi
      if [ "$ACCESS" = cloudflare ] && [ -z "$TUNNEL_TOKEN" ]; then
        say ""
        note "Create a tunnel in Cloudflare Zero Trust (Networks, Tunnels) and copy its token from the install command."
        note "Leave it empty if cloudflared already runs on this machine."
        ask_secret TUNNEL_TOKEN "Tunnel token"
      fi
      ;;
    tailscale)
      case "$TS_STATE" in
        missing) note "Tailscale is not installed here. It will be installed (from tailscale.com), then you sign in once." ;;
        loggedout) note "Tailscale is installed but not signed in. You sign in during the install." ;;
        ok) note "The Hub will be at https://${TS_NAME:-<this machine>.ts.net}." ;;
      esac
      note "Turn on HTTPS certificates for your tailnet first: https://login.tailscale.com/admin/dns"
      ;;
  esac
}

wizard_options() {
  header 3
  say "${C_B}Options${C_0}   ${C_D}Enter keeps the suggestion.${C_0}"
  say ""
  while :; do
    ask PORT "Port of the Hub on this machine" "${PORT:-8080}"
    valid_port "$PORT" || { warn "a port is a number from 1 to 65535"; continue; }
    if [ -z "$EXISTING" ] && port_busy "$PORT"; then warn "something already listens on port $PORT: pick another"; continue; fi
    break
  done
  if [ "$METHOD" = docker ]; then
    ask DIR "Folder for the Docker files" "${DIR:-/opt/postern}"
  fi
  choose CHANNEL "${CHANNEL:-stable}" \
    "stable|Stable updates|Tested releases. Recommended." \
    "beta|Beta updates|New releases a little earlier."
}

# defaults fills in what neither the flags nor the wizard decided, and checks every answer.
defaults() {
  if [ -z "$METHOD" ]; then
    [ -n "$EXISTING" ] && METHOD=$EXISTING || METHOD=$(default_method)
  fi
  [ -n "$ACCESS" ] || die "say how people reach the Hub: --access lan, domain, proxy, tailscale or cloudflare (see --help)"
  PORT=${PORT:-8080}
  DIR=${DIR:-/opt/postern}
  CHANNEL=${CHANNEL:-stable}
  valid_port "$PORT" || die "--port must be a number from 1 to 65535"
  case "$CHANNEL" in stable | beta) ;; *) die "--channel is stable or beta" ;; esac
  case "$METHOD" in docker | native) ;; *) die "unknown method $METHOD" ;; esac
  case "$DIR" in /*) ;; *) die "--dir must be an absolute path" ;; esac
  if [ -n "$EXISTING" ] && [ "$EXISTING" != "$METHOD" ]; then
    die "this machine already runs the Hub as a $([ "$EXISTING" = docker ] && echo "Docker container" || echo "systemd service"). Remove it first with --uninstall (your data stays), then install the other way."
  fi
  [ "$METHOD" = native ] && [ "$HAVE_SYSTEMD" -eq 0 ] && die "the native service needs systemd, which is not running here. Use --docker."
  case "$ACCESS" in
    lan)
      [ -n "$ADDRESS" ] || ADDRESS=$(lan_ip)
      valid_host "$ADDRESS" || die "--address must be a host name or IP address"
      ;;
    domain | proxy | cloudflare)
      DOMAIN=$(strip_url "$DOMAIN")
      [ -n "$DOMAIN" ] || die "--domain is needed with --access $ACCESS"
      valid_host "$DOMAIN" || die "--domain must be a host name like mail.example.com"
      [ -z "$EMAIL" ] || valid_email "$EMAIL" || die "--email does not look like an email address"
      [ "$ACCESS" = proxy ] && PROXY_WHERE=${PROXY_WHERE:-here}
      ;;
    tailscale) ;;
    *) die "--access must be lan, domain, proxy, tailscale or cloudflare" ;;
  esac
  if [ -n "$TUNNEL_TOKEN" ]; then
    printf '%s' "$TUNNEL_TOKEN" | grep -Eq '^[A-Za-z0-9+/=_-]{20,}$' || die "the tunnel token has characters a token never has"
  fi
  if [ -z "$EXISTING" ] && port_busy "$PORT"; then
    die "something already listens on port $PORT. Pick another with --port."
  fi
  if [ "$ACCESS" = domain ]; then
    if [ "$METHOD" = docker ] && ! caddy_is_ours_docker; then
      for p in 80 443; do
        if port_busy "$p"; then die "port $p is in use, and Caddy needs it. If you already run a web server, choose --access proxy."; fi
      done
    fi
  fi
}

caddy_is_ours_docker() { [ -f "$DIR/.env" ] && [ "$(get_env "$DIR/.env" COMPOSE_PROFILES)" = caddy ]; }

public_url() {
  case "$ACCESS" in
    lan) printf 'http://%s:%s' "$ADDRESS" "$PORT" ;;
    domain | proxy | cloudflare) printf 'https://%s' "$DOMAIN" ;;
    tailscale) [ -n "$TS_NAME" ] && printf 'https://%s' "$TS_NAME" ;;
  esac
}

access_label() {
  case "$ACCESS" in
    lan) echo "at this machine's address on your network" ;;
    domain) echo "at a domain with HTTPS, through Caddy" ;;
    proxy) echo "behind your own reverse proxy ($([ "$PROXY_WHERE" = elsewhere ] && echo "on another machine" || echo "on this machine"))" ;;
    tailscale) echo "only on Tailscale" ;;
    cloudflare) echo "through a Cloudflare Tunnel" ;;
  esac
}

wizard_review() {
  local addr
  header 4
  say "${C_B}Review${C_0}"
  say ""
  printf '  %-10s %s\n' "Runs as" "$([ "$METHOD" = docker ] && echo "Docker Compose in $DIR" || echo "the systemd service postern-hub ($BIN)")"
  printf '  %-10s %s\n' "Reached" "$(access_label)"
  addr=$(public_url || true)
  [ -n "$addr" ] || addr="https://<this machine>.<tailnet>.ts.net (known after the sign-in)"
  printf '  %-10s %s\n' "Address" "$addr"
  printf '  %-10s %s\n' "Port" "$PORT"
  printf '  %-10s %s, from %s\n' "Updates" "$CHANNEL" "$FEED"
  say ""
  say "${C_B}What happens${C_0}"
  plan_lines | sed "s/^/  $C_D-$C_0 /"
  say ""
  confirm "Install now?" y || { say "Nothing was changed."; exit 0; }
}

plan_lines() {
  if [ "$METHOD" = docker ]; then
    case "$DOCKER_STATE" in
      missing) echo "Install Docker with Docker's own script (get.docker.com)" ;;
      stopped) echo "Start Docker" ;;
      nocompose) echo "Add the Docker Compose plugin" ;;
    esac
  fi
  echo "Download the Hub ${VERSION:-(newest $CHANNEL)} for linux/$ARCH and check its signature"
  if [ "$METHOD" = docker ]; then
    echo "Write $DIR/compose.yaml and $DIR/.env, then start the container"
  else
    echo "Install $BIN, the postern-hub service and $ENV_FILE (kept if it exists)"
    echo "Create the system user $USER_NAME; data in $DATA_DIR, master key in $(dirname "$KEY_FILE")"
  fi
  case "$ACCESS" in
    domain) [ "$METHOD" = docker ] && echo "Start Caddy in Docker for $DOMAIN (ports 80 and 443)" || echo "Install Caddy and serve $DOMAIN from $CADDY_SITE" ;;
    tailscale)
      [ "$TS_STATE" = missing ] && echo "Install Tailscale (tailscale.com/install.sh)"
      [ "$TS_STATE" = ok ] || echo "Sign in to Tailscale (you open a link)"
      echo "Serve the Hub on your tailnet with HTTPS (tailscale serve)"
      ;;
    cloudflare) [ -n "$TUNNEL_TOKEN" ] && { [ "$METHOD" = docker ] && echo "Run cloudflared next to the Hub" || echo "Install cloudflared and run the tunnel as a service"; } ;;
  esac
  true
}

# ─────────────────────────────────────────────────────────────── download and verify

openssl_ready() {
  command -v openssl >/dev/null 2>&1 && openssl list -public-key-algorithms 2>/dev/null | grep -qi ed25519
}

ensure_openssl() {
  if openssl_ready; then OPENSSL_OK=1; return; fi
  # Every supported system packages OpenSSL; getting it is better than checking less.
  if [ -n "$PKG" ]; then
    try_step "Install openssl, to check signatures" pkg_install openssl || true
  fi
  if openssl_ready; then OPENSSL_OK=1; return; fi
  OPENSSL_OK=0
}

sha512_b64() {
  if [ "$OPENSSL_OK" -eq 1 ]; then
    openssl dgst -sha512 -binary "$1" | openssl base64 -A
  else
    sha512sum "$1" | awk '{print $1}'
  fi
}

# verify_sig NAME SHA512_B64 SIG_B64: the Ed25519 signature over "postern-update:v1\nNAME\nSHA".
verify_sig() {
  printf '%s\n%s\n%s' "$SIG_PREFIX" "$1" "$2" >"$TMP/msg"
  printf '%s' "$3" | openssl base64 -d -A >"$TMP/sig.bin" 2>/dev/null || return 1
  printf '%s\n' "$PUBKEY_PEM" >"$TMP/pub.pem"
  openssl pkeyutl -verify -pubin -inkey "$TMP/pub.pem" -rawin -in "$TMP/msg" -sigfile "$TMP/sig.bin" >/dev/null 2>&1
}

# manifest_entry FILE TARGET: the text between the braces of "TARGET": { ... }.
manifest_entry() {
  tr -d '\n\r' <"$1" | awk -v t="\"$2\"" '{
    i = index($0, t); if (!i) exit 1
    s = substr($0, i + length(t)); j = index(s, "{"); k = index(s, "}")
    if (!j || !k || k < j || substr(s, 1, j - 1) !~ /^[ \t]*:[ \t]*$/) exit 1
    print substr(s, j + 1, k - j - 1)
  }'
}
json_field() { printf '%s' "$1" | sed -n "s/.*\"$2\"[[:space:]]*:[[:space:]]*\"\{0,1\}\([^\",}]*\)\"\{0,1\}.*/\1/p" | head -n 1; }
matches() { printf '%s' "$1" | grep -Eq "$2"; }

SEMVER='^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$'

# download: fetches the Hub archive for this machine into $TMP/hub.tar.gz and unpacks it into
# $TMP/x. Sets NEW_VERSION, IMAGE_TAG and VERIFIED.
download() {
  local target="hub-linux-$ARCH" entry file size sha sig name got img
  ensure_openssl
  if [ -n "$VERSION" ]; then
    # A pinned version has no manifest entry: its .sig file next to it carries the proof.
    [ "$OPENSSL_OK" -eq 1 ] || die "--version needs openssl to check the signature, and it could not be installed"
    NEW_VERSION=$VERSION IMAGE_TAG=$VERSION
    name="postern-hub_${VERSION}_linux_${ARCH}.tar.gz"
    step "Download Postern Hub $VERSION" fetch "$FEED/$CHANNEL/$VERSION/$name" "$TMP/hub.tar.gz"
    fetch "$FEED/$CHANNEL/$VERSION/$name.sig" "$TMP/hub.sig" || die "no signature for $name in the feed"
    sha=$(sha512_b64 "$TMP/hub.tar.gz")
    sig=$(tr -d ' \n\r' <"$TMP/hub.sig")
    matches "$sig" '^[A-Za-z0-9+/=]+$' || die "the signature file is not base64"
    verify_sig "$name" "$sha" "$sig" || die "the signature of $name does not match: nothing was installed"
    VERIFIED=signature
  else
    fetch "$FEED/$CHANNEL/latest.json" "$TMP/latest.json" || die "could not reach the update feed at $FEED/$CHANNEL/latest.json"
    NEW_VERSION=$(tr -d '\n\r' <"$TMP/latest.json" | sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
    matches "$NEW_VERSION" "$SEMVER" || die "the feed's manifest has no valid version"
    entry=$(manifest_entry "$TMP/latest.json" "$target") || die "release $NEW_VERSION has no Hub for linux/$ARCH yet"
    file=$(json_field "$entry" file) size=$(json_field "$entry" size)
    sha=$(json_field "$entry" sha512) sig=$(json_field "$entry" sig)
    if ! matches "$file" '^[A-Za-z0-9._/-]+$' || matches "$file" '\.\.'; then die "the manifest names a strange file: $file"; fi
    matches "$size" '^[0-9]+$' || die "the manifest has no size for $target"
    matches "$sha" '^[A-Za-z0-9+/=]+$' || die "the manifest has no sha512 for $target"
    matches "$sig" '^[A-Za-z0-9+/=]+$' || die "the manifest has no signature for $target"
    name=${file##*/}
    IMAGE_TAG=$NEW_VERSION
    img=$(manifest_entry "$TMP/latest.json" hub-image || true)
    if [ -n "$img" ]; then
      got=$(json_field "$img" tag)
      matches "$got" '^[A-Za-z0-9._-]+$' && IMAGE_TAG=$got
    fi
    if [ "$OPENSSL_OK" -eq 1 ]; then
      # Checked before the download: a manifest entry that is not ours is never fetched.
      verify_sig "$name" "$sha" "$sig" || die "the signature in the manifest does not match $name: nothing was downloaded"
    fi
    step "Download Postern Hub $NEW_VERSION ($((size / 1048576)) MB)" fetch "$FEED/$CHANNEL/$file" "$TMP/hub.tar.gz"
    [ "$(wc -c <"$TMP/hub.tar.gz" | tr -d ' ')" = "$size" ] || die "the download has the wrong size: nothing was installed"
    got=$(sha512_b64 "$TMP/hub.tar.gz")
    if [ "$OPENSSL_OK" -eq 1 ]; then
      [ "$got" = "$sha" ] || die "the download does not match its signed checksum: nothing was installed"
      VERIFIED=signature
    else
      [ "$got" = "$(printf '%s' "$sha" | base64 -d | od -An -v -tx1 | tr -d ' \n')" ] || die "the download does not match the manifest's sha512: nothing was installed"
      VERIFIED=sha512
    fi
  fi
  mkdir -p "$TMP/x"
  tar -xzf "$TMP/hub.tar.gz" -C "$TMP/x" 2>>"$LOG" || die "could not unpack the download"
  [ -f "$TMP/x/postern-hub" ] || die "the download does not contain postern-hub"
  if [ "$VERIFIED" = signature ]; then
    printf '  %s%s%s Signature checked (Ed25519, the Postern release key)\n' "$C_G" "$OK_MARK" "$C_0"
  else
    printf '  %s!%s Checked against the sha512 in the manifest only: openssl is missing, so the signature could not be checked.\n' "$C_Y" "$C_0"
    case "$FEED" in
      https://*) printf '    That rests on the HTTPS connection to %s.\n' "$FEED" ;;
      *) printf '    The manifest came over plain HTTP from %s, so this only catches broken downloads.\n' "$FEED" ;;
    esac
  fi
}

# ─────────────────────────────────────────────────────────────── Docker

install_docker_engine() {
  fetch https://get.docker.com "$TMP/get-docker.sh"
  sh "$TMP/get-docker.sh"
  start_docker
}
start_docker() {
  if [ "$HAVE_SYSTEMD" -eq 1 ]; then systemctl enable --now docker
  elif command -v service >/dev/null 2>&1; then service docker start
  fi
  local i=0
  while [ $i -lt 60 ]; do
    docker info >/dev/null 2>&1 && return 0
    i=$((i + 1))
    sleep 1
  done
  echo "Docker did not answer within a minute"
  return 1
}
add_compose() {
  case "$PKG" in
    apt) pkg_install docker-compose-plugin || pkg_install docker-compose-v2 ;;
    dnf | yum) pkg_install docker-compose-plugin ;;
    *) echo "install the Docker Compose plugin yourself" && return 1 ;;
  esac
}

ensure_docker() {
  case "$DOCKER_STATE" in
    missing) step "Install Docker (get.docker.com)" install_docker_engine ;;
    stopped) step "Start Docker" start_docker ;;
    nocompose) step "Add Docker Compose" add_compose ;;
  esac
  detect_docker
  [ "$DOCKER_STATE" = ok ] || die "Docker is not ready ($DOCKER_STATE). Check 'docker info' and run the installer again."
}

dc() { (cd "$DIR" && docker compose "$@"); }

IMAGE=ghcr.io/theoriuhd/postern-hub
# The Hub updates itself only while compose.yaml follows "latest" (the updater moves that tag to
# each new image). An install with --version stays on that version, as asked.
env_tag() { if [ -n "$VERSION" ]; then printf '%s' "$IMAGE_TAG"; else printf latest; fi; }

host_tz() {
  local tz=""
  [ -r /etc/timezone ] && tz=$(head -n 1 /etc/timezone)
  [ -n "$tz" ] || tz=$(timedatectl show -p Timezone --value 2>/dev/null || true)
  [ -n "$tz" ] || tz=$(readlink /etc/localtime 2>/dev/null | sed -n 's|.*/zoneinfo/||p')
  matches "$tz" '^[A-Za-z0-9_+/-]+$' && printf '%s' "$tz" || printf 'UTC'
}

write_docker_files() {
  local src="$TMP/x/deploy/docker/compose.yaml" env="$DIR/.env" files
  [ -f "$src" ] || { echo "this release's archive has no deploy/docker/compose.yaml"; return 1; }
  install -d -m 0755 "$DIR"
  if [ -f "$DIR/compose.yaml" ] && ! cmp -s "$src" "$DIR/compose.yaml"; then cp "$DIR/compose.yaml" "$DIR/compose.yaml.bak"; fi
  install -m 0644 "$src" "$DIR/compose.yaml"
  if [ ! -f "$env" ]; then
    printf '# Postern Hub settings for compose.yaml, written by the installer.\n# Every variable: %s/configuration/\n' "$DOCS" >"$env"
  fi
  chmod 0600 "$env"
  set_env "$env" POSTERN_VERSION "$(env_tag)"
  set_env "$env" TZ "$(host_tz)"
  set_env "$env" POSTERN_PUBLIC_URL "$(public_url || true)"
  case "$ACCESS" in
    lan) set_env "$env" POSTERN_BIND "$PORT"; set_env "$env" POSTERN_TRUST_PROXY false ;;
    proxy)
      if [ "$PROXY_WHERE" = elsewhere ]; then set_env "$env" POSTERN_BIND "$PORT"; else set_env "$env" POSTERN_BIND "127.0.0.1:$PORT"; fi
      set_env "$env" POSTERN_TRUST_PROXY true
      ;;
    *) set_env "$env" POSTERN_BIND "127.0.0.1:$PORT"; set_env "$env" POSTERN_TRUST_PROXY true ;;
  esac
  if [ "$ACCESS" = domain ]; then
    set_env "$env" POSTERN_DOMAIN "$DOMAIN"
    set_env "$env" COMPOSE_PROFILES caddy
  else
    unset_env "$env" POSTERN_DOMAIN
    unset_env "$env" COMPOSE_PROFILES
  fi
  # The tunnel lives in a file of its own, so compose.override.yaml stays yours.
  if [ "$ACCESS" = cloudflare ] && [ -n "$TUNNEL_TOKEN" ]; then
    cat >"$DIR/compose.tunnel.yaml" <<'EOF'
# Cloudflare Tunnel next to the Hub, written by the Postern installer.
# In Cloudflare, the tunnel's public host name points at http://hub:8080.
services:
  cloudflared:
    image: cloudflare/cloudflared:latest
    restart: unless-stopped
    command: ["tunnel", "--no-autoupdate", "run"]
    environment:
      TUNNEL_TOKEN: ${POSTERN_TUNNEL_TOKEN:?set POSTERN_TUNNEL_TOKEN in .env}
    depends_on:
      - hub
  hub:
    environment:
      POSTERN_CLIENT_IP_HEADER: "CF-Connecting-IP"
EOF
    set_env "$env" POSTERN_TUNNEL_TOKEN "$TUNNEL_TOKEN"
    files="compose.yaml:compose.tunnel.yaml"
    [ -f "$DIR/compose.override.yaml" ] && files="$files:compose.override.yaml"
    set_env "$env" COMPOSE_FILE "$files"
  elif [ "$ACCESS" != cloudflare ]; then
    rm -f "$DIR/compose.tunnel.yaml"
    unset_env "$env" COMPOSE_FILE
    unset_env "$env" POSTERN_TUNNEL_TOKEN
  fi
}

start_docker_hub() {
  # Caddy is a profile of compose.yaml: --remove-orphans does not stop it when the profile is off.
  [ "$ACCESS" = domain ] || dc --profile caddy rm -sf caddy
  # "latest" on this machine is the release that was just checked (also on the beta channel, whose
  # versions the registry's "latest" does not name).
  if [ -z "$VERSION" ]; then
    docker pull "$IMAGE:$IMAGE_TAG" && docker tag "$IMAGE:$IMAGE_TAG" "$IMAGE:latest" || return 1
  fi
  dc up -d --remove-orphans
}

# ─────────────────────────────────────────────────────────────── native

ensure_user() {
  getent group "$USER_NAME" >/dev/null 2>&1 || groupadd --system "$USER_NAME"
  if ! getent passwd "$USER_NAME" >/dev/null 2>&1; then
    local shell=/usr/sbin/nologin
    [ -x "$shell" ] || shell=/sbin/nologin
    [ -x "$shell" ] || shell=/bin/false
    useradd --system --gid "$USER_NAME" --home-dir "$DATA_DIR" --no-create-home \
      --shell "$shell" --comment "Postern Hub" "$USER_NAME"
  fi
}

# The archive's deploy/systemd/ is the service's contract (the Hub's owner keeps it): every unit
# in it is installed, with the binary path set to $BIN.
install_units() {
  local src="$TMP/x/deploy/systemd" f n units=""
  [ -f "$src/postern-hub.service" ] || { echo "the archive has no deploy/systemd/postern-hub.service"; return 1; }
  for f in "$src"/*.service "$src"/*.path "$src"/*.timer "$src"/*.socket; do
    [ -f "$f" ] || continue
    n=${f##*/}
    # Releases up to 0.9.6 ship "--timeout 2min", which their helper can't read.
    sed -e "s|/usr/bin/postern-hub|$BIN|g" -e 's/--timeout 2min$/--timeout 2m/' "$f" >"$TMP/$n"
    install -m 0644 "$TMP/$n" "$UNIT_DIR/$n"
    units="$units $n"
  done
  # Drop-ins (postern-hub.service.d/self-update.conf turns self-updates on).
  for f in "$src"/*.service.d/*.conf; do
    [ -f "$f" ] || continue
    n=${f%/*}
    n=${n##*/}
    install -d -m 0755 "$UNIT_DIR/$n"
    install -m 0644 "$f" "$UNIT_DIR/$n/${f##*/}"
  done
  printf '%s' "${units# }" >"$TMP/units"
}

install_native_files() {
  local src="$TMP/x"
  ensure_user
  install -m 0755 "$src/postern-hub" "$BIN.new"
  [ -x "$BIN" ] && cp -p "$BIN" "$BIN.old"
  mv -f "$BIN.new" "$BIN"
  command -v restorecon >/dev/null 2>&1 && restorecon "$BIN" || true
  install_units
  install -d -m 0750 -o root -g "$USER_NAME" "$CONF_DIR"
  if [ ! -f "$ENV_FILE" ]; then
    if [ -f "$src/deploy/systemd/hub.env" ]; then
      install -m 0640 -o root -g "$USER_NAME" "$src/deploy/systemd/hub.env" "$ENV_FILE"
    else
      install -m 0640 -o root -g "$USER_NAME" /dev/null "$ENV_FILE"
    fi
  fi
  # Anything else the archive ships for the service (a README, helper scripts) stays with it.
  install -d -m 0755 /usr/local/share/postern-hub
  cp -R "$src/deploy" /usr/local/share/postern-hub/ 2>/dev/null || true
  systemctl daemon-reload
}

configure_native() {
  local listen="127.0.0.1:$PORT" url
  url=$(public_url || true)
  case "$ACCESS" in
    lan) listen="0.0.0.0:$PORT" ;;
    proxy) [ "$PROXY_WHERE" = elsewhere ] && listen="0.0.0.0:$PORT" ;;
  esac
  set_env "$ENV_FILE" POSTERN_LISTEN "$listen"
  if [ -n "$url" ]; then set_env "$ENV_FILE" POSTERN_PUBLIC_URL "$url"; else unset_env "$ENV_FILE" POSTERN_PUBLIC_URL; fi
  if [ "$ACCESS" = lan ]; then set_env "$ENV_FILE" POSTERN_TRUST_PROXY false; else set_env "$ENV_FILE" POSTERN_TRUST_PROXY true; fi
  if [ "$ACCESS" = cloudflare ]; then
    set_env "$ENV_FILE" POSTERN_CLIENT_IP_HEADER CF-Connecting-IP
    set_env "$ENV_FILE" POSTERN_TRUSTED_PROXIES "127.0.0.1,::1"
  else
    unset_env "$ENV_FILE" POSTERN_CLIENT_IP_HEADER
    unset_env "$ENV_FILE" POSTERN_TRUSTED_PROXIES
  fi
  chown root:"$USER_NAME" "$ENV_FILE"
  chmod 0640 "$ENV_FILE"
}

start_native_hub() {
  enable_self_update
  systemctl enable postern-hub
  systemctl restart postern-hub
}

# The watcher that hands a downloaded update to the root helper (deploy/systemd/README.md).
enable_self_update() {
  [ -f "$UNIT_DIR/postern-hub-update.path" ] || return 0
  systemctl enable --now postern-hub-update.path
}

# ─────────────────────────────────────────────────────────────── access

caddy_native() {
  command -v caddy >/dev/null 2>&1 || pkg_install caddy
  install -d -m 0755 /etc/caddy
  {
    echo "# Postern Hub, written by the Postern installer. See deploy/caddy/Caddyfile."
    echo "$DOMAIN {"
    [ -n "$EMAIL" ] && echo "	tls $EMAIL"
    echo "	encode zstd gzip"
    echo "	request_body {"
    echo "		max_size 40MB"
    echo "	}"
    echo "	reverse_proxy 127.0.0.1:$PORT {"
    echo "		flush_interval -1"
    echo "	}"
    echo "}"
  } >"$CADDY_SITE"
  if [ ! -f /etc/caddy/Caddyfile ] || grep -q 'root \* /usr/share/caddy' /etc/caddy/Caddyfile; then
    # The package's welcome page: keep it as Caddyfile.orig.
    [ -f /etc/caddy/Caddyfile ] && [ ! -f /etc/caddy/Caddyfile.orig ] && cp /etc/caddy/Caddyfile /etc/caddy/Caddyfile.orig
    printf 'import %s\n' "$CADDY_SITE" >/etc/caddy/Caddyfile
  elif ! grep -q "^import $CADDY_SITE" /etc/caddy/Caddyfile; then
    printf '\nimport %s\n' "$CADDY_SITE" >>/etc/caddy/Caddyfile
  fi
  caddy validate --adapter caddyfile --config /etc/caddy/Caddyfile
  systemctl enable caddy
  systemctl reload-or-restart caddy
}

install_tailscale() {
  fetch https://tailscale.com/install.sh "$TMP/tailscale-install.sh"
  sh "$TMP/tailscale-install.sh"
}

tailscale_up() {
  if [ "$TS_STATE" = ok ]; then return 0; fi
  if [ -n "${TS_AUTHKEY:-}" ]; then
    step "Sign in to Tailscale" tailscale up --auth-key="$TS_AUTHKEY"
  elif [ "$INTERACTIVE" -eq 1 ]; then
    say ""
    say "  Sign in to Tailscale: open the link below in a browser. The install goes on afterwards."
    tailscale up </dev/tty || die "Tailscale sign-in did not finish. Run '${SUDO}tailscale up', then the installer again."
  else
    die "Tailscale is not signed in. Run '${SUDO}tailscale up' (or set TS_AUTHKEY), then the installer again."
  fi
  detect_tailscale
  [ "$TS_STATE" = ok ] || die "Tailscale is still not signed in"
}

tailscale_serve() { tailscale serve --bg "$PORT"; }

cloudflared_native() {
  local deb rpm
  if ! command -v cloudflared >/dev/null 2>&1; then
    deb="https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-$ARCH.deb"
    rpm="https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-$([ "$ARCH" = amd64 ] && echo x86_64 || echo aarch64).rpm"
    case "$PKG" in
      apt) fetch "$deb" "$TMP/cloudflared.deb" && apt-get install -y -qq "$TMP/cloudflared.deb" ;;
      dnf | yum) fetch "$rpm" "$TMP/cloudflared.rpm" && "$PKG" install -y -q "$TMP/cloudflared.rpm" ;;
      *) echo "install cloudflared yourself" && return 1 ;;
    esac
  fi
  if systemctl list-unit-files cloudflared.service >/dev/null 2>&1 && [ -f /etc/systemd/system/cloudflared.service ]; then
    echo "cloudflared already runs as a service: not replacing it"
    return 0
  fi
  cloudflared service install "$TUNNEL_TOKEN"
}

setup_access() {
  case "$ACCESS" in
    domain)
      if [ "$METHOD" = native ]; then step "Set up Caddy for $DOMAIN" caddy_native; fi
      ;;
    tailscale)
      [ "$TS_STATE" = missing ] && step "Install Tailscale" install_tailscale && detect_tailscale
      tailscale_up
      step "Serve the Hub on your tailnet" tailscale_serve
      detect_tailscale
      [ -n "$TS_NAME" ] || die "could not read this machine's Tailscale name from 'tailscale status'"
      ;;
    cloudflare)
      if [ "$METHOD" = native ] && [ -n "$TUNNEL_TOKEN" ]; then step "Set up the Cloudflare Tunnel" cloudflared_native; fi
      ;;
  esac
}

# ─────────────────────────────────────────────────────────────── running

wait_healthy() {
  local i=0
  while [ $i -lt 90 ]; do
    if curl -fsS -o "$TMP/info.json" "http://127.0.0.1:$PORT/api/v1/info" 2>/dev/null; then return 0; fi
    i=$((i + 1))
    sleep 1
  done
  return 1
}

setup_code() {
  if [ "$METHOD" = docker ]; then
    dc exec -T hub cat /data/setup-code 2>/dev/null | tr -d '\r\n ' || true
  else
    cat "$DATA_DIR/setup-code" 2>/dev/null | tr -d '\r\n ' || true
  fi
}

save_state() {
  install -d -m 0750 "$CONF_DIR"
  {
    echo "# Written by the Postern installer: its answers, the defaults for the next run."
    echo "METHOD=$METHOD"
    echo "ACCESS=$ACCESS"
    echo "ADDRESS=$ADDRESS"
    echo "DOMAIN=$DOMAIN"
    echo "EMAIL=$EMAIL"
    echo "PROXY_WHERE=$PROXY_WHERE"
    echo "PORT=$PORT"
    echo "DIR=$DIR"
    echo "CHANNEL=$CHANNEL"
    [ -f "$TMP/units" ] && echo "UNITS=$(cat "$TMP/units")"
  } >"$STATE_FILE.tmp"
  # Units from an earlier run stay listed, so --uninstall finds them all.
  if [ ! -f "$TMP/units" ] && [ -f "$STATE_FILE" ]; then
    grep '^UNITS=' "$STATE_FILE" >>"$STATE_FILE.tmp" || true
  fi
  mv -f "$STATE_FILE.tmp" "$STATE_FILE"
  chmod 0640 "$STATE_FILE"
}

do_install() {
  header 5
  say "${C_B}Installing${C_0}"
  say ""
  TMP=$(mktemp -d)
  if [ "$METHOD" = docker ]; then ensure_docker; fi
  download
  # Tailscale first: its name is the Hub's address.
  [ "$ACCESS" = tailscale ] && setup_access
  if [ "$METHOD" = docker ]; then
    step "Write $DIR/compose.yaml and .env" write_docker_files
    step "Start the Hub container" start_docker_hub
  else
    step "Install the Hub and its service" install_native_files
    step "Write $ENV_FILE" configure_native
    step "Start postern-hub" start_native_hub
  fi
  save_state
  step "Wait for the Hub to answer" wait_healthy
  [ "$ACCESS" = tailscale ] || setup_access
  finish
}

finish() {
  local url code key_cmd logs ip
  url=$(public_url || true)
  code=$(setup_code)
  ip=$(lan_ip)
  header 6
  say "${C_G}${C_B}Postern Hub $NEW_VERSION is running.${C_0}"
  say ""
  case "$ACCESS" in
    lan | tailscale) say "Open        ${C_B}${C_A}$url${C_0}" ;;
    domain) say "Open        ${C_B}${C_A}$url${C_0}   ${C_D}(once $DOMAIN points here and ports 80 and 443 are open)${C_0}" ;;
    proxy | cloudflare) say "Open        ${C_B}${C_A}$url${C_0}   ${C_D}(after the step below)${C_0}" ;;
  esac
  if [ -n "$code" ]; then
    say "Setup code  ${C_B}$code${C_0}   ${C_D}(the setup page asks for it)${C_0}"
  elif grep -q '"setupRequired":false' "$TMP/info.json" 2>/dev/null; then
    say "This Hub is already set up: sign in with your account."
  fi
  case "$ACCESS" in
    proxy)
      say ""
      say "${C_B}Point your proxy at the Hub${C_0}"
      say "  Forward https://$DOMAIN to http://$([ "$PROXY_WHERE" = elsewhere ] && echo "$ip" || echo 127.0.0.1):$PORT"
      say "  with WebSockets (/api/v1/ws), request bodies up to 40 MB, and the X-Forwarded-For,"
      say "  X-Forwarded-Proto and X-Forwarded-Host headers. For Caddy that is all of it:"
      say ""
      say "    $DOMAIN {"
      say "        reverse_proxy $([ "$PROXY_WHERE" = elsewhere ] && echo "$ip" || echo 127.0.0.1):$PORT"
      say "    }"
      say ""
      say "  nginx and Traefik: $DOCS/reach/reverse-proxy/"
      [ "$PROXY_WHERE" = elsewhere ] && say "  The Hub trusts forwarded headers from private addresses (10/8, 172.16/12, 192.168/16)."
      ;;
    cloudflare)
      say ""
      say "${C_B}In Cloudflare${C_0}"
      say "  Zero Trust, Networks, Tunnels: give your tunnel the public host name $DOMAIN"
      say "  with the service http://$([ "$METHOD" = docker ] && echo hub:8080 || echo "localhost:$PORT")."
      [ -z "$TUNNEL_TOKEN" ] && say "  (cloudflared on this machine was left as it is.)"
      say "  More, including Cloudflare Access: $DOCS/reach/cloudflare/"
      ;;
    lan)
      say ""
      note "Plain HTTP on your network: no passkeys, no Google sign-in. Phones: $DOCS/reach/lan/"
      if command -v ufw >/dev/null 2>&1 && ufw status 2>/dev/null | grep -q 'Status: active'; then
        note "ufw is active: allow the port with  ${SUDO}ufw allow $PORT/tcp"
      elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
        note "firewalld is active: ${SUDO}firewall-cmd --permanent --add-port=$PORT/tcp && ${SUDO}firewall-cmd --reload"
      fi
      ;;
  esac
  if [ "$METHOD" = docker ]; then
    key_cmd="cd $DIR && ${SUDO}docker compose cp hub:/key/hub.key ~/hub.key"
    logs="cd $DIR && ${SUDO}docker compose logs -f hub"
  else
    key_cmd="${SUDO}install -m 0600 -o \"\$USER\" $KEY_FILE ~/hub.key"
    logs="journalctl -u postern-hub -f"
  fi
  say ""
  say "${C_B}Next${C_0}"
  say "  1. Open the address and create your account. You become the Hub's admin."
  say "  2. Add a mailbox: the Hub finds the settings for Gmail, Microsoft, iCloud and others."
  say "  3. Get the apps: $DOWNLOADS"
  say "  4. Back up the master key, and keep it apart from your data backups:"
  say "       $key_cmd"
  say ""
  say "Updates     automatic; by hand: $INSTALL_CMD -s -- --update"
  say "Logs        $logs"
  say "Guide       $DOCS/setup/"
  say ""
}

# ─────────────────────────────────────────────────────────────── update and uninstall

do_update() {
  [ -n "$EXISTING" ] || die "no Postern Hub is installed here. Install one with: $INSTALL_CMD"
  METHOD=$EXISTING
  PORT=${PORT:-8080}
  CHANNEL=${CHANNEL:-stable}
  say ""
  say "${C_B}Postern Hub update${C_0}   ${C_D}installed: ${EXISTING_VERSION:-unknown}, $([ "$METHOD" = docker ] && echo Docker || echo "systemd service"), $CHANNEL${C_0}"
  say ""
  TMP=$(mktemp -d)
  if [ -z "$VERSION" ]; then
    fetch "$FEED/$CHANNEL/latest.json" "$TMP/latest.json" || die "could not reach the update feed at $FEED"
    NEW_VERSION=$(tr -d '\n\r' <"$TMP/latest.json" | sed -n 's/.*"version"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
    local pinned=""
    [ "$METHOD" = docker ] && [ "$(get_env "$DIR/.env" POSTERN_VERSION)" != latest ] && pinned=1
    if [ -z "$pinned" ] && [ -n "$EXISTING_VERSION" ] && [ "$NEW_VERSION" = "$EXISTING_VERSION" ]; then
      say "Already up to date ($EXISTING_VERSION)."
      return 0
    fi
  fi
  if [ "$METHOD" = docker ]; then
    detect_docker
    [ "$DOCKER_STATE" = ok ] || die "Docker is not ready ($DOCKER_STATE)"
  fi
  download
  if [ "$METHOD" = docker ]; then
    step "Update compose.yaml" update_compose
    step "Start Postern Hub $NEW_VERSION" start_docker_hub
    step "Wait for the Hub to answer" wait_healthy
  else
    step "Install Postern Hub $NEW_VERSION" install_native_files
    step "Turn on self-updates" enable_self_update
    step "Restart postern-hub" systemctl restart postern-hub
    if ! wait_healthy; then
      warn "the new Hub did not answer: going back to ${EXISTING_VERSION:-the previous version}"
      [ -x "$BIN.old" ] && mv -f "$BIN.old" "$BIN" && systemctl restart postern-hub
      die "the update did not work; the previous version runs again. See: journalctl -u postern-hub"
    fi
    printf '  %s%s%s The Hub answers\n' "$C_G" "$OK_MARK" "$C_0"
  fi
  save_state
  say ""
  say "${C_G}Postern Hub $NEW_VERSION is running.${C_0}"
}

update_compose() {
  local src="$TMP/x/deploy/docker/compose.yaml"
  [ -f "$src" ] || { echo "this release's archive has no deploy/docker/compose.yaml"; return 1; }
  if ! cmp -s "$src" "$DIR/compose.yaml"; then
    cp "$DIR/compose.yaml" "$DIR/compose.yaml.bak"
    install -m 0644 "$src" "$DIR/compose.yaml"
  fi
  set_env "$DIR/.env" POSTERN_VERSION "$(env_tag)"
}

# ─────────────────────────────────────────────────────────────── from MailClient

# What the migration moves (set by do_migrate).
OLD_DATA=""
OLD_KEY=""
NEW_KEY=""
BACKUP=""

# new_path PATH: PATH moved along with the data and key folders.
new_path() {
  case "$1" in
    "$OLD_DATA" | "$OLD_DATA"/*) printf '%s' "$DATA_DIR${1#"$OLD_DATA"}" ;;
    "${OLD_KEY%/*}" | "${OLD_KEY%/*}"/*) printf '%s' "${KEY_FILE%/*}${1#"${OLD_KEY%/*}"}" ;;
    /etc/mailclient | /etc/mailclient/*) printf '%s' "$CONF_DIR${1#/etc/mailclient}" ;;
    *) printf '%s' "$1" ;;
  esac
}

key_inside_data() { case "$OLD_KEY" in "$OLD_DATA"/*) return 0 ;; esac; return 1; }

# Everything the old Hub needs to run again, in case the new one doesn't come up: its database,
# key, settings, unit and binary. Mail files (blobs) don't change, so they aren't copied.
migrate_backup() {
  install -d -m 0700 "$BACKUP"
  cp -p "$OLD_DATA"/hub.db* "$BACKUP"/ 2>/dev/null || true
  cp -p "$OLD_KEY" "$BACKUP"/
  [ -f "$LEGACY_ENV" ] && cp -p "$LEGACY_ENV" "$BACKUP"/
  cp -p "$LEGACY_UNIT" "$BACKUP"/
  [ -x "$(legacy_bin)" ] && cp -p "$(legacy_bin)" "$BACKUP"/
  return 0
}

# move_dir FROM TO: FROM becomes TO (an empty TO is replaced).
move_dir() {
  if [ -d "$2" ]; then rmdir "$2" || { echo "$2 already exists and is not empty"; return 1; }; fi
  install -d -m 0755 "${2%/*}"
  mv "$1" "$2"
}

migrate_move() {
  ensure_user
  move_dir "$OLD_DATA" "$DATA_DIR"
  if ! key_inside_data; then move_dir "${OLD_KEY%/*}" "${KEY_FILE%/*}"; fi
  chown -R "$USER_NAME:$USER_NAME" "$DATA_DIR" "${NEW_KEY%/*}"
  chmod 0700 "$DATA_DIR" "${NEW_KEY%/*}"
}

# The old settings with the new names (MC_ -> POSTERN_) and paths, plus what the old unit set.
migrate_env() {
  local line k v
  install -d -m 0750 -o root -g "$USER_NAME" "$CONF_DIR"
  [ -f "$ENV_FILE" ] && mv -f "$ENV_FILE" "$ENV_FILE.before-migration"
  : >"$ENV_FILE.tmp"
  if [ -f "$LEGACY_ENV" ]; then
    while IFS= read -r line || [ -n "$line" ]; do
      case "$line" in
        MC_*=* | \#MC_*=* | "# MC_"*=*)
          k=${line%%=*} v=${line#*=}
          k=$(printf '%s' "$k" | sed 's/MC_/POSTERN_/')
          case "$k" in \#*) printf '%s=%s\n' "$k" "$v" ;; *) printf '%s=%s\n' "$k" "$(new_path "$v")" ;; esac
          ;;
        POSTERN_*=*) printf '%s=%s\n' "${line%%=*}" "$(new_path "${line#*=}")" ;;
        *) printf '%s\n' "$line" ;;
      esac
    done <"$LEGACY_ENV" >>"$ENV_FILE.tmp"
  fi
  # Settings that were only in the old unit (Environment=MC_LISTEN=...).
  sed -n 's/^Environment="\{0,1\}\(MC_[A-Z0-9_]*\)=\([^"]*\)"\{0,1\}$/\1 \2/p' "$LEGACY_UNIT" |
    while read -r k v; do
      k=POSTERN_${k#MC_}
      grep -q "^$k=" "$ENV_FILE.tmp" || printf '%s=%s\n' "$k" "$(new_path "$v")" >>"$ENV_FILE.tmp"
    done
  mv -f "$ENV_FILE.tmp" "$ENV_FILE"
  set_env "$ENV_FILE" POSTERN_DATA_DIR "$DATA_DIR"
  set_env "$ENV_FILE" POSTERN_KEY_FILE "$NEW_KEY"
  chown root:"$USER_NAME" "$ENV_FILE"
  chmod 0640 "$ENV_FILE"
}

# migrate_rollback: the old Hub as it was, with the database from before.
migrate_rollback() {
  local old_user
  old_user=$(sed -n 's/^User=//p' "$LEGACY_UNIT" | tail -n 1)
  systemctl disable --now postern-hub >/dev/null 2>&1 || true
  systemctl disable --now postern-hub-update.path >/dev/null 2>&1 || true
  if [ -d "$DATA_DIR" ] && [ ! -e "$OLD_DATA" ]; then
    mv "$DATA_DIR" "$OLD_DATA"
    cp -p "$BACKUP"/hub.db* "$OLD_DATA"/ 2>/dev/null || true
    rm -f "$OLD_DATA/hub.db-wal" "$OLD_DATA/hub.db-shm"
    cp -p "$BACKUP"/hub.db-wal "$BACKUP"/hub.db-shm "$OLD_DATA"/ 2>/dev/null || true
  fi
  if ! key_inside_data && [ -d "${KEY_FILE%/*}" ] && [ ! -e "${OLD_KEY%/*}" ]; then mv "${KEY_FILE%/*}" "${OLD_KEY%/*}"; fi
  [ -n "$old_user" ] && chown -R "$old_user:" "$OLD_DATA" "${OLD_KEY%/*}"
  rm -f "$ENV_FILE" "$STATE_FILE"
  rmdir "$CONF_DIR" 2>/dev/null || true
  # The new service and binary go too, so a next run sees the old install again.
  for u in $(cat "$TMP/units" 2>/dev/null) postern-hub.service; do rm -f "${UNIT_DIR:?}/$u"; done
  rm -rf "${UNIT_DIR:?}/postern-hub.service.d" /usr/local/share/postern-hub
  rm -f "$BIN" "$BIN.old" "$BIN.new"
  systemctl daemon-reload
  systemctl enable --now "$(legacy_name)"
}

migrate_cleanup() {
  rm -f "$LEGACY_UNIT" "$(legacy_bin)"
  systemctl daemon-reload
}

do_migrate() {
  local listen url name
  [ "$HAVE_SYSTEMD" -eq 1 ] || die "systemd is not running here, and the old Hub is a systemd service"
  name=$(legacy_name)
  OLD_DATA=$(legacy_setting DATA_DIR /var/lib/mailclient)
  OLD_KEY=$(legacy_setting KEY_FILE /var/lib/mailclient-key/hub.key)
  listen=$(legacy_setting LISTEN 127.0.0.1:8080)
  url=$(legacy_setting PUBLIC_URL "")
  [ -d "$OLD_DATA" ] || die "the old Hub's data folder $OLD_DATA is missing"
  [ -f "$OLD_KEY" ] || die "the old Hub's key $OLD_KEY is missing"
  case "$OLD_DATA" in /var/lib/*) ;; *) die "the old Hub keeps its data in $OLD_DATA, outside /var/lib: move it by hand, see $DOCS/migrating-from-mailclient/" ;; esac
  if key_inside_data; then NEW_KEY=$(new_path "$OLD_KEY"); else NEW_KEY=${KEY_FILE%/*}/${OLD_KEY##*/}; fi
  if [ -n "$(ls -A "$DATA_DIR" 2>/dev/null)" ]; then die "$DATA_DIR already has data in it: nothing was changed"; fi
  if ! key_inside_data && [ -n "$(ls -A "${KEY_FILE%/*}" 2>/dev/null)" ]; then die "${KEY_FILE%/*} already has a key in it: nothing was changed"; fi
  METHOD=native
  PORT=${listen##*:}
  CHANNEL=${CHANNEL:-stable}
  DOMAIN=$(strip_url "$url")
  ACCESS=proxy PROXY_WHERE=here
  case "$listen" in 127.0.0.1:* | localhost:* | "[::1]":*) ;; *) PROXY_WHERE=elsewhere ;; esac
  BACKUP=/var/backups/postern-migration-$(date +%Y%m%d-%H%M%S)

  say ""
  say "${C_B}Move the Hub to Postern${C_0}   ${C_D}installed: ${LEGACY_VERSION:-unknown} as $name${C_0}"
  say ""
  say "This Hub was installed before MailClient became Postern, so it can't update itself."
  say "This switches it to the current setup and the newest version:"
  say "  $OLD_DATA  ->  $DATA_DIR"
  key_inside_data || say "  ${OLD_KEY%/*}  ->  ${KEY_FILE%/*}"
  say "  $LEGACY_ENV  ->  $ENV_FILE (MC_ settings renamed to POSTERN_)"
  say "  $name.service  ->  postern-hub.service, which updates itself from now on"
  say "Mail, people, devices and how the Hub is reached stay as they are. The Hub is offline"
  say "for a minute. If the new one doesn't come up, the old one is put back."
  say ""
  if [ "$INTERACTIVE" -eq 1 ] && [ "$YES" -eq 0 ]; then
    confirm "Go ahead?" y || exit 0
  fi
  TMP=$(mktemp -d)
  download
  step "Stop $name" systemctl disable --now "$name"
  step "Keep a copy of the database, key and settings in $BACKUP" migrate_backup
  step "Move the data to $DATA_DIR" migrate_move
  step "Carry the settings over to $ENV_FILE" migrate_env
  step "Install Postern Hub $NEW_VERSION and its service" install_native_files
  step "Start postern-hub" start_native_hub
  if ! wait_healthy; then
    warn "the new Hub did not answer: putting the old one back"
    migrate_rollback >>"$LOG" 2>&1 || true
    die "the move did not work; the old Hub runs again as before. See: journalctl -u postern-hub, and $LOG"
  fi
  printf '  %s%s%s The Hub answers\n' "$C_G" "$OK_MARK" "$C_0"
  save_state
  step "Remove $name.service and its binary" migrate_cleanup
  say ""
  say "${C_G}Postern Hub $NEW_VERSION is running, and from now on it updates itself.${C_0}"
  say "Settings > Hub Administration > Updates shows it, with \"Update automatically\" and \"Update now\"."
  say ""
  say "Kept, in case you want them: $BACKUP (old database, key, settings, binary),"
  say "$LEGACY_ENV, and the system user $(sed -n 's/^User=//p' "$BACKUP/${LEGACY_UNIT##*/}" | tail -n 1)."
}

do_uninstall() {
  local units u
  [ -n "$EXISTING" ] || die "no Postern Hub is installed here"
  if [ "$INTERACTIVE" -eq 1 ]; then
    confirm "Remove the Postern Hub from this machine? Your data stays." y || exit 0
  fi
  say ""
  if [ "$EXISTING" = docker ]; then
    if command -v docker >/dev/null 2>&1; then
      step "Stop and remove the containers" dc down --remove-orphans
    fi
    rm -f "$STATE_FILE"
    say ""
    say "Removed the containers. Kept:"
    say "  $DIR                          compose.yaml and .env (delete the folder if you like)"
    say "  Docker volumes postern_postern-data (mail, database, backups) and postern_postern-key (master key)"
    say ""
    say "To delete the data for good, which cannot be undone:"
    say "  ${SUDO}docker volume rm postern_postern-data postern_postern-key"
  else
    units=$(get_env "$STATE_FILE" UNITS)
    [ -n "$units" ] || units=postern-hub.service
    for u in $units; do systemctl disable --now "$u" >/dev/null 2>&1 || true; done
    systemctl disable --now postern-hub >/dev/null 2>&1 || true
    for u in $units postern-hub.service; do rm -f "${UNIT_DIR:?}/$u"; done
    rm -f "${UNIT_DIR:?}/postern-hub.service.d/self-update.conf"
    rmdir "${UNIT_DIR:?}/postern-hub.service.d" 2>/dev/null || true
    rm -f "$BIN" "$BIN.old" "$BIN.new"
    rm -rf /usr/local/share/postern-hub
    systemctl daemon-reload
    if [ -f "$CADDY_SITE" ]; then
      rm -f "$CADDY_SITE"
      sed "\|^import $CADDY_SITE\$|d" /etc/caddy/Caddyfile >/etc/caddy/Caddyfile.tmp && cat /etc/caddy/Caddyfile.tmp >/etc/caddy/Caddyfile && rm -f /etc/caddy/Caddyfile.tmp
      [ -f /etc/caddy/Caddyfile.orig ] && ! grep -q '[^[:space:]]' /etc/caddy/Caddyfile && mv -f /etc/caddy/Caddyfile.orig /etc/caddy/Caddyfile
      systemctl reload-or-restart caddy >/dev/null 2>&1 || true
    fi
    rm -f "$STATE_FILE"
    say "Removed the program and its service. Kept:"
    say "  $ENV_FILE         settings"
    say "  $DATA_DIR             mail, database, backups"
    say "  $(dirname "$KEY_FILE")         the master key"
    say "  the system user $USER_NAME"
    say ""
    say "To delete the data for good, which cannot be undone:"
    say "  ${SUDO}rm -rf $DATA_DIR $(dirname "$KEY_FILE") $CONF_DIR && ${SUDO}userdel $USER_NAME"
  fi
  if [ "$(get_env "$STATE_FILE" ACCESS 2>/dev/null)" = tailscale ] || { command -v tailscale >/dev/null 2>&1 && tailscale serve status 2>/dev/null | grep -q "127.0.0.1:${PORT:-8080}"; }; then
    say ""
    say "Tailscale still serves the old port. Stop that with: ${SUDO}tailscale serve --https=443 off"
  fi
}

# ─────────────────────────────────────────────────────────────── main

usage() {
  cat <<EOF
Postern Hub installer

  $INSTALL_CMD
  $INSTALL_CMD -s -- [options]

With no options it asks a few questions. Each answer also has an option, and --yes
runs without questions.

How it runs
  --docker              in Docker, with Docker Compose (installs Docker if it is missing)
  --native              as the systemd service postern-hub, without Docker

How people reach it
  --access MODE         lan         this machine's address on your network (plain HTTP)
                        domain      a domain with HTTPS through Caddy
                        proxy       behind your own reverse proxy
                        tailscale   only on your tailnet, with HTTPS (tailscale serve)
                        cloudflare  a Cloudflare Tunnel
  --address HOST        lan: the address devices use (default: this machine's IP address)
  --domain NAME         domain, proxy, cloudflare: the host name, e.g. mail.example.com
  --email ADDRESS       domain: email for Let's Encrypt notices (optional)
  --proxy-elsewhere     proxy: the proxy runs on another machine
  --tunnel-token TOKEN  cloudflare: the tunnel's token (or POSTERN_TUNNEL_TOKEN). Leave it
                        out when cloudflared already runs on this machine.
                        Tailscale signs in with TS_AUTHKEY when it is set.

Options
  --port N              the Hub's port on this machine (default 8080)
  --dir DIR             Docker: folder for compose.yaml and .env (default /opt/postern)
  --channel NAME        stable (default) or beta
  --version X.Y.Z       install this version instead of the newest
  -y, --yes             no questions: use the options and the defaults

Other commands
  --update              update an installed Hub to the newest version (a Hub from before
                        the rename, mailclient-hub, is moved to Postern first)
  --uninstall           remove the Hub; your data and settings stay
  -h, --help            this text

The feed is $FEED (POSTERN_UPDATE_FEED). Log: $LOG
Guide: $DOCS/setup/
EOF
}

parse_args() {
  local opt val inline
  while [ $# -gt 0 ]; do
    opt=$1 val="" inline=0
    case "$opt" in --*=*) val=${opt#*=} opt=${opt%%=*} inline=1 ;; esac
    case "$opt" in
      --access | --mode | --address | --domain | --email | --tunnel-token | --port | --dir | --channel | --version)
        if [ "$inline" -eq 0 ]; then
          [ $# -ge 2 ] || die "$opt needs a value"
          val=$2
          shift
        fi
        ;;
      *) [ "$inline" -eq 0 ] || die "$opt takes no value" ;;
    esac
    case "$opt" in
      --docker) METHOD=docker ;;
      --native) METHOD=native ;;
      --access | --mode) ACCESS=$val ;;
      --address) ADDRESS=$val ;;
      --domain) DOMAIN=$val ;;
      --email) EMAIL=$val ;;
      --proxy-elsewhere) PROXY_WHERE=elsewhere ;;
      --tunnel-token) TUNNEL_TOKEN=$val ;;
      --port) PORT=$val ;;
      --dir) DIR=$val ;;
      --channel) CHANNEL=$val ;;
      --version) VERSION=${val#v} ;;
      -y | --yes) YES=1 ;;
      --update) ACTION=update ;;
      --uninstall) ACTION=uninstall ;;
      -h | --help) usage; exit 0 ;;
      *) die "unknown option: $opt (see --help)" ;;
    esac
    shift
  done
  [ -z "$VERSION" ] || matches "$VERSION" "$SEMVER" || die "--version must look like 1.2.3"
}

cleanup() {
  if [ -n "$TMP" ] && [ -d "$TMP" ]; then rm -rf "$TMP"; fi
  if [ "$INTERACTIVE" -eq 1 ]; then stty echo 2>/dev/null </dev/tty || true; fi
}

main() {
  parse_args "$@"
  setup_output
  trap cleanup EXIT
  trap 'exit 130' INT TERM
  detect
  : >>"$LOG" && chmod 0600 "$LOG"
  printf '\n==== %s: %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$ACTION" >>"$LOG"

  if [ -n "$LEGACY_UNIT" ]; then
    case "$ACTION" in
      uninstall) die "this Hub was installed before the rename ($(legacy_name).service): remove it by hand, see $DOCS/migrating-from-mailclient/" ;;
      update) do_migrate; return ;;
    esac
    if [ "$INTERACTIVE" -eq 1 ]; then
      local what
      header 1
      say "A Hub from before the rename is installed here (${LEGACY_VERSION:-unknown version}, $(legacy_name).service)."
      say ""
      choose what migrate \
        "migrate|Move it to Postern and update|Keeps mail, settings and how it is reached. From then on it updates itself." \
        "quit|Quit|Change nothing."
      [ "$what" = migrate ] && do_migrate
      return
    fi
    die "a Hub from before the rename is installed here ($(legacy_name).service). Run again with --update to move it to Postern; data and settings stay."
  fi

  case "$ACTION" in
    update) do_update; return ;;
    uninstall) do_uninstall; return ;;
  esac

  if [ -n "$EXISTING" ] && [ "$INTERACTIVE" -eq 1 ]; then
    local what
    header 1
    say "A Postern Hub is already installed here (${EXISTING_VERSION:-unknown version}, $([ "$EXISTING" = docker ] && echo Docker || echo "systemd service"))."
    say ""
    choose what update \
      "update|Update it|Install the newest version. Settings and data stay." \
      "change|Change how it is set up|Go through the questions again. Data stays." \
      "uninstall|Remove it|Data and settings stay." \
      "quit|Quit|Change nothing."
    case "$what" in
      update) do_update; return ;;
      uninstall) do_uninstall; return ;;
      quit) return ;;
    esac
  fi

  if [ "$INTERACTIVE" -eq 1 ]; then
    wizard_machine
    wizard_access
    wizard_options
    defaults
    wizard_review
  else
    if ! (: </dev/tty) 2>/dev/null && [ "$YES" -eq 0 ]; then
      note "No terminal to ask questions in: using the options and the defaults (as with --yes)."
    fi
    defaults
    say "Installing Postern Hub ($([ "$METHOD" = docker ] && echo Docker || echo "systemd service")), reached $(access_label)."
  fi
  do_install
}

main "$@"
