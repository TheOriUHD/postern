#!/usr/bin/env bash
# Postern Hub installer for Linux (systemd).
#
#   curl -fsSL https://raw.githubusercontent.com/TheOriUHD/postern/main/deploy/install.sh | sudo bash
#
# Or download it, read it, then run it:
#
#   curl -fsSLO https://raw.githubusercontent.com/TheOriUHD/postern/main/deploy/install.sh
#   less install.sh
#   sudo bash install.sh [--version 1.4.2] [--uninstall]
#
# What it does:
#   - downloads the release archive for your CPU (amd64 or arm64) and checksums.txt
#   - verifies the SHA-256 checksum
#   - installs /usr/local/bin/postern-hub and /etc/systemd/system/postern-hub.service
#   - creates the "postern" system user and /etc/postern/hub.env (if missing)
#   - does NOT start the Hub; it prints the next steps
#
# Environment:
#   POSTERN_VERSION   version to install, e.g. 1.4.2 (default: latest release)
#   POSTERN_REPO      GitHub repository (default: TheOriUHD/postern)
#
# Prefer the .deb/.rpm packages if your distribution supports them: they upgrade
# through your package manager.

set -euo pipefail

REPO="${POSTERN_REPO:-${MAILCLIENT_REPO:-TheOriUHD/postern}}"
VERSION="${POSTERN_VERSION:-${MAILCLIENT_VERSION:-}}"
BIN_PATH=/usr/local/bin/postern-hub
UNIT_PATH=/etc/systemd/system/postern-hub.service
CONF_DIR=/etc/postern
ENV_FILE=$CONF_DIR/hub.env
USER_NAME=postern
DATA_DIR=/var/lib/postern
KEY_DIR=/var/lib/postern-key
TMP_DIR=""

info() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33mwarning:\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

cleanup() {
  if [ -n "$TMP_DIR" ] && [ -d "$TMP_DIR" ]; then
    rm -rf "$TMP_DIR"
  fi
}

usage() {
  sed -n '2,25p' "$0" 2>/dev/null | sed 's/^# \{0,1\}//' || true
}

need() {
  command -v "$1" >/dev/null 2>&1 || die "'$1' is required but not installed"
}

detect_arch() {
  local m
  m="$(uname -m)"
  case "$m" in
    x86_64|amd64) echo amd64 ;;
    aarch64|arm64) echo arm64 ;;
    *) die "unsupported CPU architecture: $m (supported: x86_64, aarch64). Try Docker or build from source." ;;
  esac
}

check_system() {
  [ "$(uname -s)" = "Linux" ] || die "this installer supports Linux only (use Docker or a release archive elsewhere)"
  if [ "$(id -u)" -ne 0 ]; then
    die "please run as root, e.g.: curl -fsSL https://raw.githubusercontent.com/${REPO}/main/deploy/install.sh | sudo bash"
  fi
  [ -d /run/systemd/system ] || die "systemd is not running on this machine; use Docker or run postern-hub manually"
  need curl
  need tar
  need install
  if ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
    die "sha256sum (coreutils) or shasum is required to verify the download"
  fi
}

resolve_version() {
  if [ -n "$VERSION" ]; then
    VERSION="${VERSION#v}"
    return
  fi
  info "Looking up the latest release of ${REPO}"
  local json
  json="$(curl -fsSL -H 'Accept: application/vnd.github+json' "https://api.github.com/repos/${REPO}/releases/latest")" \
    || die "could not query GitHub releases (set POSTERN_VERSION to skip this)"
  VERSION="$(printf '%s\n' "$json" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"v\{0,1\}\([^"]*\)".*/\1/p' | head -n 1)"
  [ -n "$VERSION" ] || die "could not determine the latest version (set POSTERN_VERSION)"
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

download_and_verify() {
  local arch="$1" archive base expected actual
  archive="postern-hub_${VERSION}_linux_${arch}.tar.gz"
  base="https://github.com/${REPO}/releases/download/v${VERSION}"

  info "Downloading ${archive}"
  curl -fsSL --proto '=https' --tlsv1.2 -o "$TMP_DIR/$archive" "$base/$archive" \
    || die "download failed: $base/$archive"
  curl -fsSL --proto '=https' --tlsv1.2 -o "$TMP_DIR/checksums.txt" "$base/checksums.txt" \
    || die "download failed: $base/checksums.txt"

  expected="$(awk -v f="$archive" '$2 == f || $2 == "*"f {print $1}' "$TMP_DIR/checksums.txt" | head -n 1)"
  [ -n "$expected" ] || die "no checksum for $archive in checksums.txt"
  actual="$(sha256_of "$TMP_DIR/$archive")"
  [ "$expected" = "$actual" ] || die "checksum mismatch for $archive (expected $expected, got $actual)"
  info "Checksum OK ($actual)"

  if command -v cosign >/dev/null 2>&1; then
    info "cosign found: you can verify the signature of checksums.txt as described in docs/security.md"
  fi

  mkdir -p "$TMP_DIR/x"
  tar -xzf "$TMP_DIR/$archive" -C "$TMP_DIR/x"
  [ -f "$TMP_DIR/x/postern-hub" ] || die "archive does not contain postern-hub"
}

ensure_user() {
  if ! getent group "$USER_NAME" >/dev/null 2>&1; then
    groupadd --system "$USER_NAME"
  fi
  if ! getent passwd "$USER_NAME" >/dev/null 2>&1; then
    local shell=/usr/sbin/nologin
    [ -x "$shell" ] || shell=/sbin/nologin
    [ -x "$shell" ] || shell=/bin/false
    useradd --system --gid "$USER_NAME" --home-dir "$DATA_DIR" --no-create-home \
      --shell "$shell" --comment "Postern Hub" "$USER_NAME"
    info "Created system user '$USER_NAME'"
  fi
}

install_files() {
  local src="$TMP_DIR/x" upgrade=0
  [ -x "$BIN_PATH" ] && upgrade=1

  install -m 0755 "$src/postern-hub" "$BIN_PATH"
  info "Installed $BIN_PATH ($("$BIN_PATH" version 2>/dev/null || echo "version unknown"))"

  if [ -f "$src/deploy/systemd/postern-hub.service" ]; then
    sed "s|^ExecStart=/usr/bin/postern-hub|ExecStart=${BIN_PATH}|" \
      "$src/deploy/systemd/postern-hub.service" > "$TMP_DIR/postern-hub.service"
    install -m 0644 "$TMP_DIR/postern-hub.service" "$UNIT_PATH"
    info "Installed $UNIT_PATH"
  else
    die "archive does not contain deploy/systemd/postern-hub.service"
  fi

  install -d -m 0750 -o root -g "$USER_NAME" "$CONF_DIR"
  if [ -f "$ENV_FILE" ]; then
    info "Keeping existing $ENV_FILE"
  elif [ -f "$src/deploy/systemd/hub.env" ]; then
    install -m 0640 -o root -g "$USER_NAME" "$src/deploy/systemd/hub.env" "$ENV_FILE"
    info "Created $ENV_FILE"
  else
    warn "archive has no deploy/systemd/hub.env; the unit's built-in defaults apply"
  fi

  install -d -m 0700 -o "$USER_NAME" -g "$USER_NAME" "$DATA_DIR" "$KEY_DIR"

  systemctl daemon-reload
  if [ "$upgrade" -eq 1 ] && systemctl is-active --quiet postern-hub; then
    info "Restarting the running Hub (migrations run automatically, with a backup first)"
    systemctl restart postern-hub
  fi
}

uninstall() {
  info "Stopping and removing Postern Hub"
  systemctl disable --now postern-hub >/dev/null 2>&1 || true
  rm -f "$UNIT_PATH" "$BIN_PATH"
  systemctl daemon-reload
  cat <<EOF

Removed the binary and the systemd unit. Kept (delete them yourself if you want):
  $ENV_FILE
  $DATA_DIR       (database, encrypted mail cache, backups)
  $KEY_DIR   (master key)
  the '$USER_NAME' system user
EOF
}

next_steps() {
  cat <<EOF

Postern Hub ${VERSION} is installed.

Next steps:
  1. Review the configuration:   sudo editor $ENV_FILE
     The Hub listens on 127.0.0.1:8080 by default. Reach it with
       - Tailscale (recommended):  sudo tailscale serve --bg 8080
       - a reverse proxy with HTTPS (Caddy, nginx, Traefik): see deploy/ in the repo
       - LAN only: set POSTERN_LISTEN=0.0.0.0:8080
     and set POSTERN_PUBLIC_URL to the URL you will use.
  2. Start the Hub:              sudo systemctl enable --now postern-hub
  3. Open the setup wizard in your browser and create the admin account.
  4. Back up the master key:     $KEY_DIR/hub.key
     It is created on first start. Store it apart from your data backups:
     without it, the data cannot be decrypted.

Check the setup:  sudo -u $USER_NAME sh -c 'set -a; . $ENV_FILE; exec $BIN_PATH doctor'
Logs:             journalctl -u postern-hub -f
Docs:             https://github.com/${REPO}/blob/main/docs/self-hosting.md
EOF
}

main() {
  local do_uninstall=0
  while [ $# -gt 0 ]; do
    case "$1" in
      --version) [ $# -ge 2 ] || die "--version needs a value"; VERSION="$2"; shift 2 ;;
      --version=*) VERSION="${1#*=}"; shift ;;
      --uninstall) do_uninstall=1; shift ;;
      -h|--help) usage; exit 0 ;;
      *) die "unknown option: $1" ;;
    esac
  done

  check_system
  if [ "$do_uninstall" -eq 1 ]; then
    uninstall
    return
  fi

  local arch
  arch="$(detect_arch)"
  resolve_version
  info "Installing Postern Hub ${VERSION} (linux/${arch})"

  TMP_DIR="$(mktemp -d)"
  trap cleanup EXIT

  download_and_verify "$arch"
  ensure_user
  install_files
  next_steps
}

# Everything above only defines functions; nothing runs until this last line, so a
# partially downloaded script cannot do anything.
main "$@"
