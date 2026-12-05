# Self-hosting the Hub

The Hub is one program with one data folder. This guide takes you from a fresh Linux machine
to your first inbox, then covers HTTPS, backups, upgrades and troubleshooting.

- [Requirements](#requirements)
- [Install](#install)
- [First run](#first-run)
- [Reaching your Hub](#reaching-your-hub)
- [HTTPS and passkeys](#https-and-passkeys)
- [Users and invites](#users-and-invites)
- [Backups and restore](#backups-and-restore)
- [Upgrades](#upgrades)
- [`doctor`](#doctor)
- [Troubleshooting](#troubleshooting)

## Requirements

| | |
|---|---|
| **OS** | Linux, amd64 or arm64. Release binaries for macOS and Windows exist, but Linux is the supported server platform. |
| **Hardware** | A Raspberry Pi 4/5 is enough for a household. Target: ≈5 users and 20 mailboxes idle under ~150 MB RAM. |
| **Disk** | Depends on how much mail you cache. Bodies newer than 30 days are prefetched (`POSTERN_BODY_CACHE_DAYS`), older ones load on demand. A few GB is plenty for most people. |
| **Network** | Outbound connections to your mail providers. No inbound ports are needed for mail sync, so it works behind NAT and CGNAT. Your devices need *some* way to reach the Hub (see below). |
| **Clock** | Keep it accurate (NTP). TOTP codes and TLS depend on it. |

The Hub is not a mail server. It doesn't receive SMTP or host addresses; it connects to the
mailboxes you already have.

## Install

### Docker Compose (recommended)

```sh
mkdir postern && cd postern
curl -fsSLO https://raw.githubusercontent.com/TheOriUHD/postern/main/deploy/docker/compose.yaml
docker compose up -d
docker compose logs -f hub
```

Then open <http://localhost:8080> on the same machine.

What you get:

- the image `ghcr.io/theoriuhd/postern-hub` (amd64 and arm64), running as a non-root user (uid 10001);
- two named volumes: `postern-data` (mounted at `/data`) and `postern-key` (the master
  key, mounted at `/key`), kept apart on purpose;
- port 8080 published on `127.0.0.1` only.

Settings go in a `.env` file next to `compose.yaml` (example: `deploy/docker/.env.example`):

| Key | Default | Meaning |
|---|---|---|
| `POSTERN_VERSION` | `latest` | Image tag. Pin a major (`1`) or minor (`1.4`) for calmer upgrades. |
| `POSTERN_BIND` | `127.0.0.1:8080` | Host address and port to publish. `8080` or `0.0.0.0:8080` for LAN access. |
| `POSTERN_DOMAIN` | | Your domain, for the Caddy profile. |
| `POSTERN_PUBLIC_URL` | | The URL people use, e.g. `https://mail.example.com`. |
| `POSTERN_TRUST_PROXY` | `false` | `true` when a proxy (Caddy, Tailscale, Cloudflare) is in front. |
| `POSTERN_RELAY_URL` | | Push relay for mobile notifications. |

Any other `POSTERN_*` variable from [configuration.md](configuration.md) can be added under the
`environment:` section of the `hub` service.

**Public HTTPS with Caddy (built into the compose file):**

```sh
cat > .env <<'EOF'
POSTERN_DOMAIN=mail.example.com
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
EOF
docker compose --profile caddy up -d
```

Point the domain's DNS `A`/`AAAA` record at the server and open ports 80 and 443. Caddy gets
and renews the certificate.

### Install script (binary + systemd)

```sh
curl -fsSL https://raw.githubusercontent.com/TheOriUHD/postern/main/deploy/install.sh -o install.sh
less install.sh
sudo bash install.sh
```

The script:

1. detects your architecture (amd64/arm64);
2. downloads the latest release and checks it against `checksums.txt`;
3. installs `/usr/local/bin/postern-hub`, the `postern` system user, the systemd unit
   `/etc/systemd/system/postern-hub.service` and `/etc/postern/hub.env` (kept if it
   already exists);
4. prints the next steps.

Then:

```sh
sudo systemctl enable --now postern-hub
journalctl -u postern-hub -f
```

Options: `--version 1.4.2` installs a specific release (or set `POSTERN_VERSION`), and
`--uninstall` removes the binary and unit (your data and key stay).

### .deb / .rpm packages

Download the package for your architecture from the releases page, then:

```sh
sudo apt install ./postern-hub_*.deb     # Debian, Ubuntu, Raspberry Pi OS
sudo dnf install ./postern-hub-*.rpm     # Fedora, RHEL, Rocky, Alma
sudo systemctl enable --now postern-hub
```

Package layout (the install script uses the same, except for the paths noted above):

| Path | What |
|---|---|
| `/usr/bin/postern-hub` | The Hub |
| `/lib/systemd/system/postern-hub.service` (deb), `/usr/lib/systemd/system/…` (rpm) | Hardened systemd unit |
| `/etc/postern/hub.env` | Configuration (yours to edit; not overwritten on upgrade) |
| `/var/lib/postern` | Data directory (database, encrypted blobs, backups) |
| `/var/lib/postern-key/hub.key` | Master key, outside the data directory |

The unit runs as the `postern` user with a read-only system, no new privileges and a
private `/tmp`. By default the Hub listens on `127.0.0.1:8080`.

### Manual binary

Release archives are named `postern-hub_<version>_<os>_<arch>.tar.gz`:

```sh
VERSION=1.0.0   # without the leading "v"
curl -fsSLO https://github.com/TheOriUHD/postern/releases/download/v$VERSION/postern-hub_${VERSION}_linux_amd64.tar.gz
curl -fsSLO https://github.com/TheOriUHD/postern/releases/download/v$VERSION/checksums.txt
sha256sum --check --ignore-missing checksums.txt
tar xzf postern-hub_${VERSION}_linux_amd64.tar.gz
./postern-hub --data-dir ./data
```

The archive also contains the systemd unit and `hub.env` under `deploy/systemd/`.

### From source

See [development.md](development.md). `scripts/build-hub.sh` builds the web app and a static
Hub binary into `hub/bin/`.

## First run

Open the Hub in a browser. Until an admin exists, it shows the **setup wizard**.

Whoever completes the wizard becomes the Hub's administrator, and a new Hub can be reachable
before you get to it (a scanner watching certificate logs finds a fresh HTTPS name within
minutes). So the wizard asks for a **setup code** that only someone with access to the server
can read. The Hub prints it to its log on every start until setup is done:

```
level=WARN msg="This Hub is not set up yet. Open it in a browser and enter the setup code K7QF-2M9X-H4TC …"
```

or show it any time with:

```sh
postern-hub setup-code                        # packages: run as the service user, see doctor below
docker compose exec hub postern-hub setup-code
journalctl -u postern-hub | grep "setup code" # packages, from the log
```

`postern-hub doctor` shows it too. The code is stored in `<data-dir>/setup-code` and deleted once
setup is done. A browser on the Hub's own machine (`http://localhost:8080`, with no proxy in
between) doesn't need it.

1. **Name your Hub**, e.g. "Smith Family Mail", and enter the setup code when asked.
2. **Create the admin account:** name, email and a password of at least 10 characters.
   This email is your Hub login; it doesn't have to be one of your mailboxes.
3. **Check reachability.** The wizard shows how the Hub sees itself (public URL, HTTPS) and
   what that means, for example "No public HTTPS URL: passkeys and Google sign-in are
   unavailable".
4. **Add your first mailbox.** Enter your email address; the Hub detects the provider and
   shows the easiest way to connect. See the [provider guides](providers/).

Afterwards, in **Settings → Security**, add a passkey or turn on TOTP. One login holds every
mailbox, so it should be strong.

Prefer the command line? `postern-hub admin create-user` creates users without the wizard.

## Reaching your Hub

Your devices need to reach the Hub. Pick one:

| Option | Good for | HTTPS / passkeys |
|---|---|---|
| **Tailscale** (recommended) | Most people. Nothing is exposed publicly. | Yes (`*.ts.net` certificates) |
| **Reverse proxy + domain** | A public URL, Google OAuth, passkeys | Yes |
| **Cloudflare Tunnel** | No open ports | Yes (Cloudflare decrypts traffic in transit) |
| **LAN only** | A desktop at home | Only with your own certificates |

Whatever you choose, set `POSTERN_PUBLIC_URL` to the exact URL you type in the browser, and set
`POSTERN_TRUST_PROXY=true` when something proxies requests to the Hub.

### Tailscale

Install Tailscale on the Hub machine and your devices. In the Tailscale admin console, enable
**MagicDNS** and **HTTPS certificates**. Then on the Hub machine:

```sh
sudo tailscale serve --bg 8080
```

The Hub is now at `https://<machine>.<tailnet>.ts.net`, with a valid certificate, reachable
only from your tailnet. Set:

```sh
POSTERN_PUBLIC_URL=https://<machine>.<tailnet>.ts.net
POSTERN_TRUST_PROXY=true
```

More, including Docker: [`deploy/tailscale/README.md`](../deploy/tailscale/README.md).

### Reverse proxy

Ready-made configs:

| Proxy | File |
|---|---|
| Caddy | [`deploy/caddy/Caddyfile`](../deploy/caddy/Caddyfile) (or the `caddy` profile in `compose.yaml`) |
| nginx | [`deploy/nginx/postern.conf`](../deploy/nginx/postern.conf) |
| Traefik | [`deploy/traefik/`](../deploy/traefik/) (Docker labels) |

Requirements for any proxy:

- forward WebSocket upgrades for `/api/v1/ws` (`Upgrade` and `Connection` headers);
- pass the original `Host` header, or set `X-Forwarded-Host` and `POSTERN_TRUST_PROXY=true`;
- with `POSTERN_TRUST_PROXY=true`, set `POSTERN_TRUSTED_PROXIES` to the proxy's address (see
  [Client IP behind a proxy](configuration.md#client-ip-behind-a-proxy));
- set `X-Forwarded-Proto` so the Hub knows the request came in over HTTPS;
- allow request bodies at least as large as `POSTERN_MAX_UPLOAD_MB` (25 MB by default);
- don't buffer or time out long-lived WebSocket connections too early (an hour or more is fine;
  clients ping every 30 seconds).

### Cloudflare Tunnel

Create a tunnel in the Cloudflare Zero Trust dashboard and add a public hostname, e.g.
`mail.example.com` → `http://localhost:8080` (or `http://hub:8080` when `cloudflared` runs in
the same Compose project). WebSockets work through tunnels. Then set:

```sh
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
POSTERN_CLIENT_IP_HEADER=CF-Connecting-IP
```

With `POSTERN_CLIENT_IP_HEADER` the Hub takes the visitor's address from Cloudflare's header
instead of `X-Forwarded-For` (see [Client IP behind a proxy](configuration.md#client-ip-behind-a-proxy)).
Cloudflare terminates TLS, so it can see your traffic in transit. If that bothers you, use
Tailscale. Step-by-step with `cloudflared`: [`deploy/cloudflared/README.md`](../deploy/cloudflared/README.md).

### LAN only

Make the Hub listen on your network: `POSTERN_LISTEN=0.0.0.0:8080` (packages) or
`POSTERN_BIND=8080` (Docker). Set `POSTERN_PUBLIC_URL=http://<lan-ip>:8080`.
Phones only sync while at home, and without HTTPS passkeys and Google OAuth are unavailable.
Password + TOTP works.

Don't forward plain HTTP from your router to the internet.

## HTTPS and passkeys

Passkeys (WebAuthn) need a secure context: HTTPS on a real domain, or `localhost`. Over plain
HTTP the Hub reports passkeys as unavailable and offers password + TOTP. The Google OAuth path
also needs an HTTPS public URL (or `localhost`) registered with your Google client.

Ways to get HTTPS:

1. **Tailscale serve** (see above): zero configuration certificates on `*.ts.net`.
2. **A reverse proxy** with automatic certificates (Caddy does this by default).
3. **The Hub itself**, with Let's Encrypt:

   ```sh
   POSTERN_TLS_DOMAIN=mail.example.com
   POSTERN_TLS_EMAIL=you@example.com
   POSTERN_PUBLIC_URL=https://mail.example.com
   ```

   The Hub then listens on `:443` and `:80` and stores certificates in `<data-dir>/acme`.
   Binding these ports as a non-root user needs `CAP_NET_BIND_SERVICE`. With systemd, add a
   drop-in (`sudo systemctl edit postern-hub`):

   ```ini
   [Service]
   AmbientCapabilities=CAP_NET_BIND_SERVICE
   CapabilityBoundingSet=CAP_NET_BIND_SERVICE
   ```

4. **Your own certificate:** `POSTERN_TLS_CERT` and `POSTERN_TLS_KEY` (PEM files readable by the Hub user).

Changing the domain later invalidates existing passkeys (they're bound to the domain). Add a
new passkey after moving.

## Users and invites

A Hub can hold several people. Each user has their own mailboxes, settings and encryption key.

- **Invite:** Admin → Users → Invite. Share the link (`https://<hub>/invite/<code>`). Or
  `postern-hub admin invite`.
- **Registration** is `invite` (only invited people can join) or `closed`. Change it in
  Admin → Settings.
- **Single sign-on:** connect your identity provider with the `POSTERN_OIDC_*` variables
  ([configuration.md](configuration.md#single-sign-on-oidc)).
- **Locked out?** `postern-hub admin reset-password` and `postern-hub admin disable-2fa`.

## Backups and restore

Everything lives in two places:

| What | Where (packages) | Where (Docker) |
|---|---|---|
| Data directory | `/var/lib/postern` | volume `postern-data` (`/data`) |
| Master key | `/var/lib/postern-key/hub.key` | volume `postern-key` (`/key/hub.key`) |

**Back up both, and store them separately.** Data is encrypted with the key. A backup without
the key is useless to a thief, and also useless to you.

### Scheduled backups

The Hub takes a consistent snapshot (SQLite online backup plus blobs) every
`POSTERN_BACKUP_INTERVAL` (default `24h`) into `POSTERN_BACKUP_DIR` (default `<data-dir>/backups`) and
keeps the last `POSTERN_BACKUP_KEEP` (default 7). Before each schema migration it also writes
`pre-migrate-<timestamp>.db` there.

Copy the backup directory off the machine regularly (restic, borg, rsync, your NAS's backup
tool). Copy the key file once, to somewhere else (a password manager works well).

**Deleted accounts stay in backups.** Deleting a user removes their data and their encryption
key from the live database, but the scheduled backups (up to `POSTERN_BACKUP_KEEP` days) and the
`pre-migrate-*.db` copies still hold both until they are rotated out or deleted. Anyone with the
backup directory and the master key can restore them. If you promise people deletion (GDPR),
delete or rotate the backups too: remove the `pre-migrate-*.db` files after an upgrade went
well, and keep `POSTERN_BACKUP_DIR` (and its off-site copies) on a schedule you can name.

### Manual backup

```sh
# packages
sudo -u postern bash -c 'set -a; . /etc/postern/hub.env; exec postern-hub backup --out /var/lib/postern/backups/manual'
# Docker
docker compose exec hub postern-hub backup --out /data/backups/manual
```

### Restore

Stop the Hub first.

```sh
# packages
sudo systemctl stop postern-hub
sudo -u postern bash -c 'set -a; . /etc/postern/hub.env; exec postern-hub restore --from /path/to/backup'
sudo systemctl start postern-hub

# Docker
docker compose stop hub
docker compose run --rm hub restore --from /data/backups/<backup>
docker compose start hub
```

Restoring onto a new machine: install the Hub, put the **same key file** in place, restore,
start. Devices reconnect on their own if the URL stays the same.

## Upgrades

- **Docker:** `docker compose pull && docker compose up -d`
- **Packages:** install the new `.deb`/`.rpm`; the service restarts.
- **Install script:** run it again.

On start, the Hub runs schema migrations automatically, after writing a pre-migration backup.
It never updates itself; the admin panel tells you when a new version is out.

Downgrades are not supported. To go back, restore the pre-migration backup with the older
version.

Apps keep working with Hubs that are a few minor versions older, but update the Hub regularly:
it receives the security fixes.

## `doctor`

```sh
# packages
sudo -u postern bash -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
# Docker
docker compose exec hub postern-hub doctor
```

`doctor` checks your configuration, reachability, TLS, DNS, clock skew, free disk space,
OAuth client setup, provider connectivity and data integrity, and explains what to fix.
Please include its output in bug reports. It is designed not to print secrets, but skim it
for anything you'd rather keep private before posting.

## Troubleshooting

**I can't open the Hub from another device.**
It listens on `127.0.0.1` by default. Use Tailscale or a proxy, or set `POSTERN_LISTEN=0.0.0.0:8080`
(packages) / `POSTERN_BIND=8080` (Docker) for LAN access. Check the firewall.

**Requests fail with "Cross-origin request rejected" or a CSRF error.**
The Hub compares the browser's `Origin` with its own address. Set `POSTERN_PUBLIC_URL` to the exact
URL you use (scheme, host and port), and make sure your proxy passes the `Host` header (or
`X-Forwarded-Host` with `POSTERN_TRUST_PROXY=true`).

**The app says it's offline / doesn't update live.**
The WebSocket at `/api/v1/ws` isn't getting through. Add the upgrade headers to your proxy
config (see `deploy/nginx/postern.conf`).

**Passkeys aren't offered.**
You're on plain HTTP or an IP address. See [HTTPS and passkeys](#https-and-passkeys).

**Google says `redirect_uri_mismatch`.**
The redirect URI in your Google client must be exactly `{POSTERN_PUBLIC_URL}/api/v1/oauth/callback/google`.
See [providers/gmail.md](providers/gmail.md).

**The Hub doesn't start: "read key file" or a decryption error.**
The key file is missing, unreadable by the Hub user, or sealed and `POSTERN_KEY_PASSPHRASE` is
missing or wrong. If the key is truly lost, the encrypted data can't be recovered. Your mail is
still safe at your providers: start with a fresh data directory and reconnect your mailboxes.

**Docker: "permission denied" on `/data`.**
The container runs as uid 10001. Named volumes work out of the box. For a bind mount, run
`sudo chown -R 10001:10001 ./data ./key` first.

**TOTP codes are rejected.**
Check the clock on the Hub and on your phone (`timedatectl`).

**A mailbox shows "auth error".**
The provider rejected the credentials (password changed, app password revoked, token expired).
Open Settings → Mailboxes and reconnect it. With Gmail OAuth, make sure the consent screen is
"In production"; "Testing" tokens expire after 7 days.

Still stuck? Open a discussion or issue and include the `doctor` output and the relevant log
lines (`journalctl -u postern-hub` or `docker compose logs hub`). Remove anything private.
