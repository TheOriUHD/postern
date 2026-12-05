# Configuration

The Hub is configured with **environment variables** (`POSTERN_*`) and a few **command-line
flags**. Flags win over environment variables. There is no config file to edit by default;
packages put the variables in `/etc/postern/hub.env` and Docker Compose reads them from
`.env` next to `compose.yaml`.

**Legacy names.** Installs from before the rename to Postern used `MC_*` (and `MAILCLIENT_*` for
the Docker Compose and installer variables). Those names are still read as a fallback, so an
existing `/etc/mailclient/hub.env` keeps working unchanged. When both names are set, the
`POSTERN_*` one wins and `postern-hub doctor` warns about the ignored `MC_*` line. See
[migrating-from-mailclient.md](migrating-from-mailclient.md).

Most settings that change at runtime (Hub name, registration, Google/Microsoft OAuth clients)
can also be set in the **admin panel** of the web app.

Value formats:

- **Booleans** accept `1`, `true`, `yes`, `on` (case-insensitive). Anything else is false.
- **Durations** use Go syntax: `30m`, `12h`, `24h`, `168h`. `0` disables.
- Leading and trailing spaces are trimmed.

## Command-line flags

These global flags work with every command (`serve`, `doctor`, `backup`, ...).
Both `--flag value` and `--flag=value` work.

| Flag | Env var | Default | Meaning |
|---|---|---|---|
| `--data-dir DIR` | `POSTERN_DATA_DIR` | `./data` | Data directory: database, encrypted blobs, backups. Made absolute at startup. |
| `--listen ADDR` | `POSTERN_LISTEN` | `:8080` | Address to listen on, e.g. `127.0.0.1:8080` or `:8080`. |
| `--public-url URL` | `POSTERN_PUBLIC_URL` | _(empty)_ | Public URL of this Hub, e.g. `https://mail.example.com`. |
| `--key-file PATH` | `POSTERN_KEY_FILE` | `<data-dir>/hub.key` | Master key file. |
| `--log-level LEVEL` | `POSTERN_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. |
| `--dev` | `POSTERN_DEV` | off | Development mode. `--dev=false` turns it off again. |
| `-h`, `--help` | | | Print usage. |

## Commands

```
postern-hub [serve] [flags]          Run the Hub (default command)
postern-hub admin <command> [flags]  create-user, list-users, reset-password,
                                        disable-2fa, delete-user, invite
postern-hub backup [--out DIR]       Write a consistent backup of the data directory
postern-hub restore --from PATH      Restore a backup (stop the Hub first)
postern-hub doctor                   Check configuration, connectivity and data integrity
postern-hub setup-code               Print the one-time code for first-run setup
postern-hub keygen [--sealed]        Create a new master key file
postern-hub rotate-key [--sealed]    Re-encrypt all data keys with a new master key
postern-hub version                  Print version information
postern-hub help                     Print usage
```

The released binary is called `postern-hub`. In a source checkout it's `hub`
(`go run ./cmd/hub doctor`). In Docker: `docker compose exec hub postern-hub doctor`.

Commands other than `serve` read the same configuration, so run them with the same
environment as the service. With the packages:

```sh
sudo -u postern bash -c 'set -a; . /etc/postern/hub.env; exec postern-hub doctor'
```

## Environment variables

### Core

| Variable | Default | Meaning |
|---|---|---|
| `POSTERN_DATA_DIR` | `./data` | Data directory. Holds `hub.db` (SQLite), `blobs/` (encrypted bodies, attachments, uploads), `backups/` and `acme/` (certificates). Created with mode `0700` if missing. |
| `POSTERN_LISTEN` | `:8080` | Listen address. With `POSTERN_TLS_DOMAIN` set and this left at `:8080`, the Hub listens on `:443` instead. |
| `POSTERN_PUBLIC_URL` | _(empty)_ | The URL people use to reach the Hub, without a trailing slash. Must be an absolute `http://` or `https://` URL. Used for links (invites, pairing), OAuth redirect URIs, passkeys and the same-origin check. Empty = derived from each request. |
| `POSTERN_KEY_FILE` | `<data-dir>/hub.key` | Master key file. Created (mode `0600`) on first start if missing. **Keep it outside the data dir and back it up separately**; packages use `/var/lib/postern-key/hub.key`, Docker uses `/key/hub.key`. |
| `POSTERN_KEY_PASSPHRASE` | _(empty)_ | Unlocks a *sealed* key file (see `keygen --sealed`). Prefer a Docker secret or a systemd credential over a plain env file. |
| `POSTERN_LOG_LEVEL` | `info` | `debug`, `info`, `warn` (or `warning`), `error`. |
| `POSTERN_LOG_FORMAT` | `text` | `text` or `json`. |
| `POSTERN_DEV` | off | Development mode: relaxed checks (for example, private addresses allowed for autodiscovery and the image proxy) and `debug` logs when the level is `info`. **Never use in production.** |
| `POSTERN_TRUST_PROXY` | off | Trust `X-Forwarded-For`, `X-Forwarded-Proto` and `X-Forwarded-Host` from a reverse proxy. Turn on **only** when the Hub is reachable solely through your proxy. See [Client IP behind a proxy](#client-ip-behind-a-proxy). |
| `POSTERN_TRUSTED_PROXIES` | loopback and private networks | Comma-separated IPs or CIDRs of the proxies allowed to tell the Hub the client IP (with `POSTERN_TRUST_PROXY`). Default: `127.0.0.0/8,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,fc00::/7`. Narrow it to your proxy's address when you can. |
| `POSTERN_CLIENT_IP_HEADER` | _(empty)_ | A header your proxy sets to the client IP, which then wins over `X-Forwarded-For`. Behind Cloudflare (a proxied DNS record or `cloudflared`): `CF-Connecting-IP`. Only honored from a trusted proxy. |
| `POSTERN_WEB_DIR` | _(empty)_ | Serve the web app from this directory instead of the copy embedded in the binary. Useful for development or custom builds. |
| `POSTERN_EXIT_ON_STDIN_CLOSE` | off | **For the desktop app only.** `1` makes `hub serve` shut down when its standard input, a pipe held by the parent process, closes. Never set it under systemd, Docker, launchd or a shell pipeline. See [Desktop app](#desktop-app). |

### TLS (when the Hub terminates HTTPS itself)

Usually a reverse proxy or Tailscale handles HTTPS. If you want the Hub to do it:

| Variable | Default | Meaning |
|---|---|---|
| `POSTERN_TLS_DOMAIN` | _(empty)_ | Get a certificate automatically from Let's Encrypt (ACME) for this domain. The Hub listens on `:443` (unless `POSTERN_LISTEN` is changed from `:8080`) and on `:80` for ACME challenges and HTTP→HTTPS redirects. Certificates are cached in `<data-dir>/acme`. |
| `POSTERN_TLS_EMAIL` | _(empty)_ | Contact email for the ACME account (expiry notices). |
| `POSTERN_TLS_CERT` | _(empty)_ | Path to a PEM certificate (chain). Must be set together with `POSTERN_TLS_KEY`. |
| `POSTERN_TLS_KEY` | _(empty)_ | Path to the PEM private key for `POSTERN_TLS_CERT`. |

Ports 80 and 443 are privileged: a non-root Hub needs the `CAP_NET_BIND_SERVICE` capability
to bind them. A reverse proxy is usually simpler; see
[self-hosting.md](self-hosting.md#https-and-passkeys).

### Access gateway (Cloudflare Access)

| Variable | Default | Meaning |
|---|---|---|
| `POSTERN_ACCESS_CLIENT_ID` | _(empty)_ | Client ID of a Cloudflare Access **service token** that guards the Hub's public address. Set together with `POSTERN_ACCESS_CLIENT_SECRET`. |
| `POSTERN_ACCESS_CLIENT_SECRET` | _(empty)_ | Its client secret. |

With both set, the Hub hands the token to signed-in apps only: in the pairing QR code (shown in
the signed-in web app), in the app sign-in redirect and in every token-carrying `AuthResult`
(`edgeHeaders`). The mobile app, the desktop app and their device engines then send
`CF-Access-Client-Id` / `CF-Access-Client-Secret` on every request to the Hub, WebSockets
included. Browsers pass Access themselves (for example with a one-time email code). It is a
second lock in front of the Hub's own sign-in, never a replacement. Setup:
[deploy/cloudflared/README.md](../deploy/cloudflared/README.md#lock-it-with-cloudflare-access).

Device engines (`hub engine`) read the headers from `POSTERN_HUB_EDGE_HEADERS` (a JSON object; like
`POSTERN_HUB_TOKEN`, never a command-line flag). A gateway block counts as "Hub unreachable": the
device keeps working offline and is never signed out by it.

### Push notifications

| Variable | Default | Meaning |
|---|---|---|
| `POSTERN_RELAY_URL` | _(empty = off)_ | Push relay for mobile notifications. The official relay URL is published with each release (placeholder: `https://relay.example.org`). Empty disables relay push; Web Push and UnifiedPush still work. See [relay.md](relay.md). |

### Single sign-on (OIDC)

| Variable | Default | Meaning |
|---|---|---|
| `POSTERN_OIDC_ISSUER` | _(empty)_ | Issuer URL of your identity provider, e.g. `https://auth.example.com/application/o/postern/`. Empty disables SSO. |
| `POSTERN_OIDC_CLIENT_ID` | _(empty)_ | Client ID registered with the IdP. |
| `POSTERN_OIDC_CLIENT_SECRET` | _(empty)_ | Client secret. |
| `POSTERN_OIDC_NAME` | `Single sign-on` | Button label on the sign-in page, e.g. `Authentik`. |
| `POSTERN_OIDC_AUTO_REGISTER` | off | Create a Hub account automatically for new OIDC users. Off = only people who already have a Hub account can sign in with SSO. |
| `POSTERN_OIDC_LINK_BY_EMAIL` | off | On someone's first SSO sign-in, link the identity to an existing Hub account with the same (verified) email. Off = existing accounts can't sign in with SSO; only accounts created by SSO (`POSTERN_OIDC_AUTO_REGISTER`) or already linked can. Turn it on only if your identity provider verifies email addresses and nobody else can register one of your users' addresses there. Even when on, an account whose sign-in email changed in the last 7 days is not linked. |

Register the redirect URI `{POSTERN_PUBLIC_URL}/api/v1/auth/oidc/callback` with your IdP.

### Mail providers

| Variable | Default | Meaning |
|---|---|---|
| `POSTERN_GOOGLE_CLIENT_ID` | _(empty)_ | Your own Google OAuth client ID for the Gmail API path. Can also be set in the admin panel. See [providers/gmail.md](providers/gmail.md). |
| `POSTERN_GOOGLE_CLIENT_SECRET` | _(empty)_ | Its client secret. |
| `POSTERN_MICROSOFT_CLIENT_ID` | _(empty)_ | Microsoft (Entra) application client ID. Can also be set in the admin panel. See [providers/microsoft.md](providers/microsoft.md). |
| `POSTERN_MICROSOFT_TENANT` | `common` | `common`, `organizations`, `consumers`, or a tenant ID / domain. |

Values set by environment variable show as "from environment" in the admin panel.

### Backups

| Variable | Default | Meaning |
|---|---|---|
| `POSTERN_BACKUP_INTERVAL` | `24h` | How often to take a scheduled backup. `0` disables scheduled backups. |
| `POSTERN_BACKUP_KEEP` | `7` | How many scheduled backups to keep. |
| `POSTERN_BACKUP_DIR` | `<data-dir>/backups` | Where backups go. Before each schema migration the Hub also writes `pre-migrate-<timestamp>.db` here. |

Backups never contain the key file. Back it up separately.

### Storage and sync

| Variable | Default | Meaning |
|---|---|---|
| `POSTERN_MAX_UPLOAD_MB` | `25` | Largest attachment upload, in MB. |
| `POSTERN_BODY_CACHE_DAYS` | `30` | Prefetch message bodies newer than this many days. Older bodies load on demand. |
| `POSTERN_BACKFILL_DAYS` | `0` | How far back to sync history, in days. `0` = everything. |
| `POSTERN_HUB_MAIL_COPY_DAYS` | `30` | How many days after you last used the web app the Hub keeps its copy of your mail. Minimum `1`. See below. |
| `POSTERN_RULES_ALLOW_LAN` | off | Let rule webhooks and alert channels (ntfy, Discord, Gotify) reach addresses in private networks (`10/8`, `172.16/12`, `192.168/16`, `100.64/10`, `fc00::/7`), e.g. a Gotify or Home Assistant in your LAN. Loopback and link-local addresses stay blocked. See [rules](rules.md#alerts). |

**The Hub's mail copy.** The desktop and mobile apps read mail straight from
your provider; only the web app needs the Hub to hold a copy. So the Hub keeps
one only while the web app is in use:

- For 7 days after your last visit the copy is kept fully up to date.
- After that the Hub only watches your inbox (for notifications, rules and
  snoozes). The copy stays where it is. If you open the web app again it
  catches up from where it stopped, usually in a few seconds.
- `POSTERN_HUB_MAIL_COPY_DAYS` after your last visit the copy is deleted. The next
  visit downloads your mailbox again, which takes minutes for a large one.

A longer time means more of your mail stays on the Hub's disk while you only
use the apps. If `POSTERN_HUB_MAIL_COPY_DAYS` is below 7, the copy is deleted as
soon as that many days have passed. To keep the copy for good, each person can
switch on "Keep a full copy of my mail on my Hub" in their settings.

## Client IP behind a proxy

The Hub uses the client IP for rate limits (sign-in, setup, pairing) and in the security log and
device list. With `POSTERN_TRUST_PROXY` off it uses the TCP peer address, which behind a proxy is
the proxy itself. With it on, and only for requests that come from a trusted proxy
(`POSTERN_TRUSTED_PROXIES`):

1. `POSTERN_CLIENT_IP_HEADER`, when set and present (e.g. `CF-Connecting-IP`).
2. Otherwise `X-Forwarded-For`, read **from the right**: the Hub skips entries that are trusted
   proxies and takes the first one that isn't. Proxies such as nginx
   (`$proxy_add_x_forwarded_for`), Cloudflare and `cloudflared` append to whatever the client sent,
   so the left-most entries are the client's to invent and are never used.
3. Otherwise `X-Real-IP`.

Typical settings:

| Setup | Settings |
|---|---|
| Caddy or nginx on the same host | `POSTERN_TRUST_PROXY=true`, `POSTERN_TRUSTED_PROXIES=127.0.0.1,::1` |
| Proxy in the same Docker network | `POSTERN_TRUST_PROXY=true` (the default trusts private networks), or the network's subnet |
| Cloudflare Tunnel (`cloudflared` on the host) | `POSTERN_TRUST_PROXY=true`, `POSTERN_CLIENT_IP_HEADER=CF-Connecting-IP`, `POSTERN_TRUSTED_PROXIES=127.0.0.1,::1` |

With the default (private networks trusted), a device on your LAN that talks to the Hub directly
can still choose the IP the Hub records. Narrow `POSTERN_TRUSTED_PROXIES` if that matters, or
don't expose the Hub port to the LAN.

## Examples

**Behind Caddy on a VPS** (`/etc/postern/hub.env`):

```sh
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
POSTERN_TRUSTED_PROXIES=127.0.0.1,::1
POSTERN_DATA_DIR=/var/lib/postern
POSTERN_KEY_FILE=/var/lib/postern-key/hub.key
```

**At home over Tailscale** (`tailscale serve` proxies HTTPS to the Hub):

```sh
POSTERN_LISTEN=127.0.0.1:8080
POSTERN_PUBLIC_URL=https://hub.your-tailnet.ts.net
POSTERN_TRUST_PROXY=true
```

**LAN only, no HTTPS:**

```sh
POSTERN_LISTEN=0.0.0.0:8080
POSTERN_PUBLIC_URL=http://192.168.1.20:8080
```

Passkeys and Google sign-in won't be available on plain HTTP; password + TOTP still works.

## Push relay configuration

The push relay is a separate service with its own `RELAY_*`, `APNS_*` and `FCM_*` variables.
See [relay.md](relay.md#configuration).

## Desktop app

The desktop app has no Hub configuration of its own: you enter the Hub URL on first launch.
`POSTERN_DISABLE_UPDATES=1` turns off its update check. See [apps.md](apps.md#desktop).

When the desktop app runs a Hub on the computer ("Run a Hub on this computer"), it starts
`hub serve` with `POSTERN_EXIT_ON_STDIN_CLOSE=1` and a pipe as standard input that it keeps open while
the Hub should run. When the app quits or dies the pipe closes and the Hub shuts down cleanly (on
Windows the only clean stop). **This variable is meant for the desktop app only.** Never set it for
a Hub run by systemd, Docker, launchd or a shell pipeline: without it, and whenever stdin is not a
pipe (a terminal, `/dev/null`, a file), the Hub never stops because of its standard input. The
desktop app's mail process (`hub engine`) always stops this way and needs no variable.

One process per data folder: `hub serve` locks `<data-dir>/hub.lock` and `hub engine` locks
`<data-dir>/engine.lock` (flock on Linux and macOS, `LockFileEx` on Windows; the system releases the
lock when the process exits or crashes, so a leftover file never blocks a start). A second
`hub engine` on the same folder exits at once with code `4` (code `3` is a sign-out by the Hub).
