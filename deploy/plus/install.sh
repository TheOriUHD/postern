#!/usr/bin/env bash
# Install or upgrade Postern+ on Ubuntu 24.04 from a bundle made by
# deploy/plus/build.sh. Safe to run again: it upgrades binaries, portal, units
# and Caddy's config, and keeps /etc/postern-plus/plus.env and all data.
#
# Usage (as root, from the unpacked bundle):
#   ./install.sh [--plus-host plus.posternmail.app] [--hub-domain hub.posternmail.app] [--webmail-host webmail.posternmail.app]
#                [--acme-email plus@posternmail.app] [--no-firewall] [--no-caddy-repo]
#                [--no-ssh-hardening]
#
# What it does:
#   - packages: caddy (official repo), ufw, unattended-upgrades, polkitd, sqlite3, restic
#   - users: postern-plus (the service); group postern-sock (Hub sockets: caddy,
#     postern-plus and every Hub's dynamic user)
#   - files: /usr/local/bin/postern-{plus,hub}, /usr/local/sbin/postern-plus-admin, /usr/local/share/postern-plus/portal,
#     /etc/systemd/system/postern-plus.service and postern-hub@.service,
#     /etc/polkit-1/rules.d/50-postern-plus.rules, /etc/dbus-1/system.d/postern-plus.conf, /etc/caddy/Caddyfile,
#     /etc/systemd/journald.conf.d/postern-plus.conf, /etc/postern-plus/{plus.env,hubs/}
#   - backups: postern-plus-backup.timer (restic, nightly) once /etc/postern-plus/backup.env exists
#   - firewall: SSH, 80, 443 only
#   - SSH: keys only (when a key is installed), and fail2ban for repeated attempts
#   - restarts postern-plus (Hubs keep running; it restarts them only after an upgrade
#     of postern-hub, one by one) and reloads Caddy
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
plus_host="plus.posternmail.app"
hub_domain="hub.posternmail.app"
webmail_host="webmail.posternmail.app"
acme_email="plus@posternmail.app"
firewall=1
caddy_repo=1
ssh_hardening=1
while [ $# -gt 0 ]; do
  case "$1" in
    --plus-host) plus_host="$2"; shift 2 ;;
    --hub-domain) hub_domain="$2"; shift 2 ;;
    --webmail-host) webmail_host="$2"; shift 2 ;;
    --acme-email) acme_email="$2"; shift 2 ;;
    --no-firewall) firewall=0; shift ;;
    --no-caddy-repo) caddy_repo=0; shift ;;
    --no-ssh-hardening) ssh_hardening=0; shift ;;
    -h|--help) sed -n '2,23p' "$0"; exit 0 ;;
    *) echo "unknown option: $1" >&2; exit 2 ;;
  esac
done

say() { printf '\033[1m==> %s\033[0m\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" = 0 ] || die "run as root (sudo $0)"
# shellcheck source=/dev/null
. /etc/os-release
[ "${ID:-}" = ubuntu ] || die "this installer is for Ubuntu (found ${ID:-unknown})"
case "${VERSION_ID:-}" in 24.04|24.10|25.04|25.10|26.04) ;; *) echo "warning: tested on Ubuntu 24.04, found ${VERSION_ID:-?}" >&2 ;; esac
for f in bin/postern-plus bin/postern-hub postern-plus-admin portal/index.html postern-plus.service postern-hub@.service 50-postern-plus.rules postern-plus-dbus.conf Caddyfile plus.env.example journald-postern.conf postern-plus-backup postern-plus-restore-hub postern-plus-backup.service postern-plus-backup.timer backup.env.example; do
  [ -e "$HERE/$f" ] || die "$f is missing next to install.sh (use a bundle from deploy/plus/build.sh)"
done

say "Packages"
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq ca-certificates curl gnupg debian-keyring debian-archive-keyring apt-transport-https \
  ufw unattended-upgrades polkitd sqlite3 restic fail2ban python3-systemd >/dev/null
if [ "$caddy_repo" = 1 ] && [ ! -f /etc/apt/sources.list.d/caddy-stable.list ]; then
  curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/gpg.key | gpg --dearmor --yes -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
  curl -fsSL https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt > /etc/apt/sources.list.d/caddy-stable.list
  apt-get update -qq
fi
apt-get install -y -qq caddy >/dev/null
dpkg-reconfigure -f noninteractive unattended-upgrades >/dev/null 2>&1 || true

say "Users and folders"
getent group postern-sock >/dev/null || groupadd --system postern-sock
id postern-plus >/dev/null 2>&1 || useradd --system --home-dir /var/lib/postern-plus --no-create-home --shell /usr/sbin/nologin postern-plus
usermod -aG postern-sock postern-plus
usermod -aG postern-sock caddy
install -d -m 0750 -o root -g postern-plus /etc/postern-plus
install -d -m 0750 -o postern-plus -g postern-plus /etc/postern-plus/hubs
install -d -m 0755 /usr/local/share/postern-plus

say "Binaries and portal"
hub_changed=0
if ! cmp -s "$HERE/bin/postern-hub" /usr/local/bin/postern-hub; then hub_changed=1; fi
install -m 0755 -o root -g root "$HERE/bin/postern-plus" /usr/local/bin/postern-plus.new
install -m 0755 -o root -g root "$HERE/bin/postern-hub" /usr/local/bin/postern-hub.new
install -m 0755 -o root -g root "$HERE/postern-plus-admin" /usr/local/sbin/postern-plus-admin
install -m 0755 -o root -g root "$HERE/postern-plus-backup" /usr/local/sbin/postern-plus-backup
install -m 0755 -o root -g root "$HERE/postern-plus-restore-hub" /usr/local/sbin/postern-plus-restore-hub
install -m 0755 -o root -g root "$HERE/postern-plus-update-hub" /usr/local/sbin/postern-plus-update-hub
mv -f /usr/local/bin/postern-plus.new /usr/local/bin/postern-plus
mv -f /usr/local/bin/postern-hub.new /usr/local/bin/postern-hub
rm -rf /usr/local/share/postern-plus/portal.new
cp -R "$HERE/portal" /usr/local/share/postern-plus/portal.new
chmod -R u=rwX,go=rX /usr/local/share/postern-plus/portal.new
rm -rf /usr/local/share/postern-plus/portal.old
[ -d /usr/local/share/postern-plus/portal ] && mv /usr/local/share/postern-plus/portal /usr/local/share/postern-plus/portal.old
mv /usr/local/share/postern-plus/portal.new /usr/local/share/postern-plus/portal
rm -rf /usr/local/share/postern-plus/portal.old

say "Configuration"
if [ ! -f /etc/postern-plus/plus.env ]; then
  secret="$(head -c 32 /dev/urandom | base64 | tr -d '/+=' | head -c 43)"
  sed -e "s|^POSTERN_PLUS_WEBHOOK_SECRET=.*|POSTERN_PLUS_WEBHOOK_SECRET=${secret}|" \
      -e "s|^POSTERN_PLUS_URL=.*|POSTERN_PLUS_URL=https://${plus_host}|" \
      -e "s|^POSTERN_PLUS_HUB_DOMAIN=.*|POSTERN_PLUS_HUB_DOMAIN=${hub_domain}|" \
      -e "s|^POSTERN_PLUS_WEBMAIL_URL=.*|POSTERN_PLUS_WEBMAIL_URL=https://${webmail_host}|" \
      "$HERE/plus.env.example" > /etc/postern-plus/plus.env
  echo "   wrote /etc/postern-plus/plus.env: fill in the email and Google/Microsoft settings"
fi
chown root:postern-plus /etc/postern-plus/plus.env
chmod 0640 /etc/postern-plus/plus.env

install -m 0644 "$HERE/postern-plus.service" /etc/systemd/system/postern-plus.service
install -m 0644 "$HERE/postern-hub@.service" /etc/systemd/system/postern-hub@.service
install -m 0644 "$HERE/postern-plus-backup.service" /etc/systemd/system/postern-plus-backup.service
install -m 0644 "$HERE/postern-plus-backup.timer" /etc/systemd/system/postern-plus-backup.timer
install -m 0644 "$HERE/backup.env.example" /etc/postern-plus/backup.env.example
install -d -m 0755 /etc/polkit-1/rules.d
install -m 0644 "$HERE/50-postern-plus.rules" /etc/polkit-1/rules.d/50-postern-plus.rules
install -d -m 0755 /etc/systemd/journald.conf.d
install -m 0644 "$HERE/journald-postern.conf" /etc/systemd/journald.conf.d/postern-plus.conf
systemctl restart systemd-journald
systemctl try-restart polkit.service 2>/dev/null || true
install -d -m 0755 /etc/dbus-1/system.d
install -m 0644 "$HERE/postern-plus-dbus.conf" /etc/dbus-1/system.d/postern-plus.conf
systemctl reload dbus.service 2>/dev/null || true

# Caddy: the domains as environment of caddy.service.
install -m 0644 "$HERE/Caddyfile" /etc/caddy/Caddyfile
install -d -m 0755 /etc/systemd/system/caddy.service.d
cat > /etc/systemd/system/caddy.service.d/postern-plus.conf <<CONF
[Service]
Environment=PLUS_HOST=${plus_host}
Environment=HUB_DOMAIN=${hub_domain}
Environment=WEBMAIL_HOST=${webmail_host}
Environment=ACME_EMAIL=${acme_email}
# Caddy passes unlock requests on, so the same applies to it.
MemorySwapMax=0
LimitCORE=0
# For the admin socket (see the Caddyfile).
RuntimeDirectory=caddy
RuntimeDirectoryMode=0750
CONF
systemctl daemon-reload
for u in postern-plus.service postern-hub@.service; do
  systemd-analyze verify "/etc/systemd/system/$u" 2>&1 | grep -v "^$" | sed 's/^/   systemd-analyze: /' || true
done
caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile >/dev/null 2>&1 \
  || { PLUS_HOST="$plus_host" HUB_DOMAIN="$hub_domain" WEBMAIL_HOST="$webmail_host" ACME_EMAIL="$acme_email" caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile; die "the Caddyfile doesn't validate"; }

if [ "$firewall" = 1 ]; then
  say "Firewall"
  ufw default deny incoming >/dev/null
  ufw default allow outgoing >/dev/null
  ufw allow OpenSSH >/dev/null
  ufw allow 80/tcp >/dev/null
  ufw allow 443/tcp >/dev/null
  ufw allow 443/udp >/dev/null
  ufw --force enable >/dev/null
fi

if [ "$ssh_hardening" = 1 ]; then
  say "SSH and fail2ban"
  # Password logins go off only when a key is there to get back in with.
  keys=/root/.ssh/authorized_keys
  if [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != root ]; then
    keys="$(getent passwd "$SUDO_USER" | cut -d: -f6)/.ssh/authorized_keys"
  fi
  if grep -qE '^[^#]*(ssh-|ecdsa-|sk-)' "$keys" 2>/dev/null; then
    cat > /etc/ssh/sshd_config.d/00-postern-hardening.conf <<CONF
# Key-only SSH. Undo: delete this file, then: systemctl reload ssh
PermitRootLogin prohibit-password
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
X11Forwarding no
MaxAuthTries 4
LoginGraceTime 30
CONF
    if sshd -t; then systemctl reload ssh; else rm /etc/ssh/sshd_config.d/00-postern-hardening.conf; die "sshd refuses the hardened config"; fi
  else
    echo "   warning: no SSH key in $keys, password logins stay on. Add a key and run install.sh again."
  fi
  banaction=""
  [ "$firewall" = 1 ] && banaction="banaction = ufw"
  cat > /etc/fail2ban/jail.d/postern.local <<CONF
# Unban: fail2ban-client set sshd unbanip <ip>
[DEFAULT]
$banaction
bantime = 1h
bantime.increment = true
bantime.maxtime = 1w
findtime = 10m
maxretry = 5

[sshd]
enabled = true
backend = systemd
CONF
  systemctl enable fail2ban >/dev/null 2>&1
  systemctl restart fail2ban
fi

say "Services"
if [ -f /etc/postern-plus/backup.env ]; then
  chmod 0600 /etc/postern-plus/backup.env
  systemctl enable --now postern-plus-backup.timer >/dev/null 2>&1
else
  echo "   backups are off: copy /etc/postern-plus/backup.env.example to backup.env, fill it in, run install.sh again"
fi
systemctl enable caddy >/dev/null 2>&1
systemctl restart caddy
systemctl enable postern-plus >/dev/null 2>&1
# The doctor sees the same environment as the service (the unit's defaults, then plus.env).
if /usr/local/sbin/postern-plus-admin doctor; then
  systemctl restart postern-plus
  if [ "$hub_changed" = 1 ]; then
    # A new postern-hub: restart the running Hubs one by one.
    for unit in $(systemctl list-units --plain --no-legend --state=active 'postern-hub@*.service' | awk '{print $1}'); do
      systemctl restart "$unit" && sleep 1
    done
  fi
  say "Postern+ $(cat "$HERE/VERSION" 2>/dev/null || echo) is running: https://${plus_host}"
else
  echo
  echo "postern-plus isn't started yet: fix the FAIL lines above in /etc/postern-plus/plus.env,"
  echo "then run: systemctl restart postern-plus"
fi
