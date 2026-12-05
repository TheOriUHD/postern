#!/bin/sh
# nfpm postinstall for the postern-hub .deb/.rpm.
#   deb: $1 = "configure", $2 = previously installed version ("" on first install)
#   rpm: $1 = number of installed instances (1 = first install, 2+ = upgrade)
set -eu

USER_NAME=postern
DATA_DIR=/var/lib/postern
KEY_DIR=/var/lib/postern-key
CONF_DIR=/etc/postern
ENV_FILE=$CONF_DIR/hub.env

is_upgrade=0
case "${1:-}" in
  configure) [ -n "${2:-}" ] && is_upgrade=1 ;;
  1) is_upgrade=0 ;;
  [2-9]*) is_upgrade=1 ;;
esac

nologin_shell() {
  for s in /usr/sbin/nologin /sbin/nologin /usr/bin/false /bin/false; do
    if [ -x "$s" ]; then echo "$s"; return; fi
  done
  echo /bin/false
}

if ! getent group "$USER_NAME" >/dev/null 2>&1; then
  if command -v groupadd >/dev/null 2>&1; then
    groupadd --system "$USER_NAME"
  else
    addgroup --system "$USER_NAME"
  fi
fi
if ! getent passwd "$USER_NAME" >/dev/null 2>&1; then
  if command -v useradd >/dev/null 2>&1; then
    useradd --system --gid "$USER_NAME" --home-dir "$DATA_DIR" --no-create-home \
      --shell "$(nologin_shell)" --comment "Postern Hub" "$USER_NAME"
  else
    adduser --system --ingroup "$USER_NAME" --home "$DATA_DIR" --no-create-home \
      --shell "$(nologin_shell)" --gecos "Postern Hub" "$USER_NAME"
  fi
fi

# Data and key directories (systemd's StateDirectory= also manages them; creating them
# here lets admin commands run before the service has started once).
for d in "$DATA_DIR" "$KEY_DIR"; do
  mkdir -p "$d"
  chown "$USER_NAME:$USER_NAME" "$d"
  chmod 0700 "$d"
done

mkdir -p "$CONF_DIR"
chown "root:$USER_NAME" "$CONF_DIR"
chmod 0750 "$CONF_DIR"
if [ -f "$ENV_FILE" ]; then
  chown "root:$USER_NAME" "$ENV_FILE"
  chmod 0640 "$ENV_FILE"
fi

if [ -d /run/systemd/system ]; then
  systemctl daemon-reload >/dev/null 2>&1 || true
  if [ "$is_upgrade" -eq 1 ]; then
    # Restart only if it was running; schema migrations run (with a backup) on start.
    systemctl try-restart postern-hub.service >/dev/null 2>&1 || true
  fi
fi

if [ "$is_upgrade" -eq 0 ]; then
  cat <<'EOF'

Postern Hub is installed (not started yet).

  1. Review the configuration:   sudo editor /etc/postern/hub.env
     By default the Hub only listens on 127.0.0.1:8080. Put Tailscale serve or a
     reverse proxy in front, or set POSTERN_LISTEN=0.0.0.0:8080 for LAN-only use.
  2. Start it:                   sudo systemctl enable --now postern-hub
  3. Open the setup wizard:      http://localhost:8080 (or your public URL)
  4. Back up the master key:     /var/lib/postern-key/hub.key
     (created on first start; without it your data cannot be decrypted)

Check your setup:  sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
Logs:              journalctl -u postern-hub -f
Docs:              https://github.com/TheOriUHD/postern/blob/main/docs/self-hosting.md

EOF
fi
exit 0
