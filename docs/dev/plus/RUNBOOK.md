# Postern+ runbook

How to set up, upgrade and operate the Postern+ server. Architecture:
[ARCHITECTURE.md](ARCHITECTURE.md). Files: [`deploy/plus/`](../../../deploy/plus/).

## Server

One VM is enough for the beta: Ubuntu 24.04, 4 vCPU, 8 GB RAM, 160 GB+ disk (each Hub is
capped at 1 GB RAM and uses ~50–150 MB idle; mail storage is the plan limit, 15 GB or 60 GB per
Hub, so watch disk). IPv4 and IPv6.

DNS (Cloudflare, **DNS only / grey cloud**, so Caddy terminates TLS and can answer the ACME
challenge):

| Name | Type | Value |
|---|---|---|
| `plus.posternmail.app` | A / AAAA | the server |
| `*.hub.posternmail.app` | A / AAAA | the server |

Email: Cloudflare Email Sending on `posternmail.app` (SPF, DKIM, DMARC records from the
Cloudflare dashboard), senders `no-reply@` and `billing@`; `plus@` receives replies (Email
Routing to the support inbox).

## Install

On a Mac with the repository:

```sh
deploy/plus/build.sh --arch amd64          # → dist/plus/postern-plus-<version>-linux-amd64.tar.gz
scp dist/plus/postern-plus-*-linux-amd64.tar.gz plus:/tmp/
```

On the server (as root):

```sh
cd /tmp && tar xzf postern-plus-*-linux-amd64.tar.gz
./postern-plus-bundle/install.sh            # --plus-host / --hub-domain for other domains
```

`install.sh` installs Caddy (official apt repository), ufw (SSH, 80, 443 only),
unattended-upgrades, the users (`postern-plus`; group `postern-sock` for Caddy and the Hub
sockets), the binaries, the portal, the systemd units, the polkit rule and journald limits,
creates `/etc/postern-plus/plus.env` once (with a random webhook secret), runs
`postern-plus doctor` and starts the service when the doctor is happy.

Then fill in `/etc/postern-plus/plus.env` (email credentials, Google and Microsoft client ids)
and `systemctl restart postern-plus`. Check everything with:

```sh
sudo postern-plus-admin doctor
```

Make yourself operator (needs an account and 2FA on it):

```sh
sudo postern-plus-admin operator add you@example.com
```

Sign-up is invite-only. Access codes: in the portal at `/ops` → Access codes, or

```sh
sudo postern-plus-admin access-code add --note "friends" [--uses 10] [--expires 2027-01-31]
sudo postern-plus-admin access-code list
sudo postern-plus-admin access-code revoke CODE
```


`postern-plus-admin` runs the CLI as `postern-plus` with exactly the service's configuration
(the unit's defaults, then `plus.env` on top), so a setting in `plus.env` always wins.

## Upgrade

Build a new bundle and run `install.sh` again. It replaces the binaries, the portal, the units
and the Caddyfile, keeps `plus.env` and all data, restarts `postern-plus`, and restarts running
Hubs one by one only when `postern-hub` changed.

Only the Hub binary: `sudo postern-plus-update-hub ./postern-hub`. It backs up every `hub.db`,
swaps the binary, restarts the Hubs one by one and checks each. If one doesn't come up, it puts
the previous version back. Backups: `/root/hub-updates/<time>/`. Exit code 3 means a Hub that
was unlocked came back locked.

**Always `systemctl restart postern-hub@<id>`, never `stop` + `start`.** Over a restart (also
after a crash) systemd holds the unlocked keys in memory, sealed with the Hub's key, and the new
process takes them back, so mail keeps being fetched. A `stop` drops them: that Hub fetches no
mail until its owner opens an app or webmail. That happened with every update by hand from
2026-12-22 to 2026-12-24. The keys are never on disk, a reboot clears them, and they no longer
count 15 minutes after the Hub shut down (`keykeep.MaxAway`).

Is a Hub unlocked? `systemctl show postern-hub@<id> -p NFileDescriptorStore` (1 = keys kept).

## Backups

Must exist before real customers. Back up nightly, off the machine, keep 30 days (the deletion
promise in the portal and in the privacy policy says backups age out within 30 days):

- `/var/lib/postern-plus/` — `plus.db` (use `sqlite3 plus.db ".backup /backup/plus.db"`, not a
  file copy) and `plus.key`. **Without `plus.key` the TOTP secrets, Hub secrets and the OIDC key
  can't be read.** Keep a second copy of `plus.key` offline.
- `/var/lib/private/postern-hubs/` and `/var/lib/private/postern-hub-keys/` — every Hub's data
  and key. Mail in the index is encrypted with the users' encryption passwords; mailbox
  credentials with the Hub key.
- `/etc/postern-plus/` — `plus.env` and the Hubs' env files.

`install.sh` sets this up as `postern-plus-backup.timer` (nightly at 03:30, restic): copy
`/etc/postern-plus/backup.env.example` to `backup.env` (an S3-compatible bucket, a repository
password file), run `install.sh` again, and test it with `sudo systemctl start
postern-plus-backup`. It backs up an SQLite `.backup` of `plus.db`, `plus.key`, every Hub's own
nightly backup (`<Hub data>/backups`, consistent copies the Hub writes) and key, and
`/etc/postern-plus`, then keeps 30 daily snapshots. OVH VM snapshots are a second layer, not a
replacement.

Restore one Hub: `sudo postern-plus-restore-hub <id>` (newest snapshot; a snapshot id as
second argument). It stops the Hub, restores its newest backup as the Hub's own user (the
previous data stays in `pre-restore-*` in its data folder) and starts it again. Whole server:
`restic restore latest --target /`, then `sqlite3`-copy `plus.db` back from
`/var/backups/postern-plus/`, run `install.sh`, and start `postern-plus` (not rehearsed yet).

## Daily operation

| Task | How |
|---|---|
| Service log | `journalctl -u postern-plus -f` |
| A Hub's log | `journalctl -u postern-hub@<id> -f` |
| Hubs running | `systemctl list-units 'postern-hub@*'` |
| Restart a Hub | portal `/ops` → Hubs → Restart, or `systemctl restart postern-hub@<id>` |
| Find a customer | portal `/ops` → Customers (search by email) |
| Extend a trial / comp a plan | `/ops` → customer → Plan |
| Suspend (abuse) | `/ops` → customer → Suspend: sign-in blocked, the owner's Hub stops |
| Audit | `/ops` → Audit (sign-ins, plan changes, deletions; never mail data) |
| Caddy certificates | `journalctl -u caddy` (one per Hub, issued on first visit) |

Logs never contain mail content, passwords or keys. The journal keeps 14 days and at most
2 GB (`/etc/systemd/journald.conf.d/postern-plus.conf`). Caddy writes no access logs.

## When something breaks

- **A Hub shows `failed`** in `/ops`: `journalctl -u postern-hub@<id> -n 100`. The scheduler
  retries provisioning every 5 minutes; after a fix, `/ops` → Restart.
- **A Hub keeps crashing**: the unit stops after 5 crashes in 10 minutes
  (`systemctl reset-failed postern-hub@<id>` after fixing).
- **"Hub unavailable" in the portal**: the Hub isn't answering on its socket. Check
  `systemctl status postern-hub@<id>`; `ls -l /run/postern-hubs/<id>/`.
- **No certificate for a Hub**: `curl -s 'http://127.0.0.1:8790/internal/caddy/ask?domain=<id>.hub.posternmail.app'`
  must answer 200; Let's Encrypt allows 50 new certificates per registered domain per week
  (fine for the beta; past that, switch to a wildcard certificate with the Cloudflare DNS
  challenge).
- **Emails don't arrive**: the service log shows each send failure with the provider's
  answer; the doctor checks the mailer configuration.
- **The service can't start Hubs** ("Interactive authentication required"): the polkit rule is
  missing or polkit didn't reload — `ls /etc/polkit-1/rules.d/50-postern-plus.rules`,
  `systemctl restart polkit`.

## Security notes

- Only 22, 80 and 443 are open. SSH: keys only (`PasswordAuthentication no` in
  `/etc/ssh/sshd_config.d/`), root login off once an admin user exists.
- The service listens on 127.0.0.1 only; Hubs on Unix sockets only. `/hosted/*` (the
  service → Hub API) isn't reachable through Caddy.
- Each Hub runs as its own dynamic user with a private view of the file system, no D-Bus, and
  memory/task limits. Hosted Hubs refuse mail servers on private and loopback addresses.
- The polkit rule lets `postern-plus` start, stop, restart and clean `postern-hub@<id>`
  units and nothing else. systemd's own D-Bus policy lets only root call `CleanUnit`, so
  `/etc/dbus-1/system.d/postern-plus.conf` allows that one method for `postern-plus`; polkit
  still decides which units. Without it, deleting a customer stops the Hub but leaves its data
  ("Access denied" in the log, retried every few minutes).
- Unattended security upgrades are on. Reboots for kernel updates: pick a quiet hour; Hubs come
  back with `postern-plus`, but locked: a reboot clears the kept keys, and a locked Hub fetches
  no mail until its owner opens an app or webmail.
- Secrets: `plus.env` (0640 root:postern-plus), `plus.key` (0600), Hub env files (0640). Rotate
  `POSTERN_PLUS_WEBHOOK_SECRET` together with the provider's dashboard.

## Before real customers

Billing is off by default (`POSTERN_PLUS_BILLING=off`: free, no plans or invoices, nothing is
suspended for not paying). The fake test provider is ignored in production. Charging needs a merchant of record implementing the `Billing` interface
(`hub/internal/plus/billing.go`), backups as above, and the legal pages (imprint and
privacy) linked through `POSTERN_PLUS_LEGAL_*`.
