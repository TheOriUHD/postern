---
description: Instructions for AI agents that install, configure or troubleshoot a Postern Hub - the facts, paths, commands, checks and rules to follow, and where the Markdown docs are.
sidebar: For AI agents
os: [docker, debian, fedora, raspi, windows, desktop]
---

# For AI agents

This page is written for AI coding agents with shell access that set up or look after a
Postern Hub for a person. It is the short, exact version of the docs: facts, commands, checks
and rules. People can read it too. For a ready-made prompt, see [Set up with an AI
agent](setup-with-ai.md).

## Reading these docs

- Every page is plain Markdown at its address with `.md` instead of the trailing slash:
  `https://docs.posternmail.app/setup.md`. Section pages are also at
  `.../index.md` (for example `/docs/reach/index.md`).
- `https://docs.posternmail.app/llms.txt` lists every page with a one-line description, in
  reading order. `https://docs.posternmail.app/llms-full.txt` is all pages in one file.
- In the Markdown, a line such as `**Debian and Ubuntu, Fedora and RHEL and Raspberry Pi OS:**`
  starts the instructions for those install methods. Follow only the ones for the method in
  use.
- The docs are built from the `docs/` folder of https://github.com/TheOriUHD/postern. When the
  docs and the code disagree, the code is right; tell the person.

## Facts

| | |
|---|---|
| What Postern is | A self-hosted mail client: the Hub (one Go binary, `postern-hub`) plus web, Mac, Windows, Linux, iOS and Android apps. Not a mail server: it connects to existing mailboxes over IMAP/SMTP, the Gmail API, Microsoft Graph or JMAP. |
| Status | Beta (0.10.x). Releases are published: the installer `https://updates.posternmail.app/install` (Docker or systemd, checks the Ed25519 signature) and `https://updates.posternmail.app/install.ps1` for a Windows service, the image `ghcr.io/theoriuhd/postern-hub`, `.deb`/`.rpm` and archives on [GitHub releases](https://github.com/TheOriUHD/postern/releases). The Hub updates itself when installed with the installer or with the compose `updater` service. Desktop apps: [download page](https://posternmail.app/download/). iPhone, iPad, Apple Watch: App Store (the Mac app is there too). Android: experimental, build from source. |
| Install | `curl -fsSLo install.sh https://updates.posternmail.app/install`, read it, then `sudo sh install.sh` (wizard) or `sudo sh install.sh --docker\|--native --access lan\|domain\|proxy\|tailscale\|cloudflare [--domain NAME] --yes`. Log: `/var/log/postern-install.log`; answers: `/etc/postern/install.conf`. `--update`, `--uninstall` (keeps data). |
| Push relay | Official: `POSTERN_RELAY_URL=https://relay.posternmail.app` (App Store apps only, no Android). |
| Server platform | Linux, amd64 or arm64. systemd for the binary install; Docker Engine 23+ with Compose for the container. Windows Server 2019 or newer, or Windows 10 (1809+) or 11, x64 or ARM64, as a Windows service ([Setup on Windows](setup-windows.md)). |
| Build tools | Only to build from source: Go 1.27+ (`hub/go.mod`), Node.js 24+, pnpm 11 via `corepack enable` (`package.json`). The installer needs none of these. |
| Default listen address | `127.0.0.1:8080`. Never expose plain HTTP publicly. |
| Health check | `curl -fsS http://127.0.0.1:8080/api/v1/info` returns JSON; `"setupRequired":true` until the admin account exists. |
| Configuration | Environment variables `POSTERN_*` ([Configuration](configuration.md)). Legacy `MC_*` names are still read. |
| First admin | Created in the browser setup, protected by a one-time setup code (`postern-hub setup-code`). |
| Secrets | The master key file, the setup code, `POSTERN_*_SECRET` values, `POSTERN_KEY_PASSPHRASE`, mailbox passwords and tokens. |

## Paths and commands for the method in use

::: os docker
| | |
|---|---|
| Compose project | `/opt/postern` (installer default, `--dir`) with `compose.yaml` and `.env`; a hand-made project is wherever its `compose.yaml` is |
| Image | `ghcr.io/theoriuhd/postern-hub`, tag from `POSTERN_VERSION` in `.env`; the `updater` service updates only the tag `latest` |
| Variables | `.env` for `POSTERN_PUBLIC_URL`, `POSTERN_TRUST_PROXY`, `POSTERN_RELAY_URL`, `POSTERN_LOG_FORMAT`, `POSTERN_BIND`, `POSTERN_DOMAIN`, `POSTERN_VERSION`, `TZ`; anything else in `compose.override.yaml` next to it, under `services: hub: environment:` |
| Data, key | volumes `postern_postern-data` (`/data`) and `postern_postern-key` (`/key/hub.key`) |
| Run a command | `cd /opt/postern && sudo docker compose exec hub postern-hub <command>` (`docker compose run --rm hub <command>` while stopped) |
| Apply changes | `sudo docker compose up -d` |
| Logs | `sudo docker compose logs -f hub` |
| Upgrade | automatic (Settings › Admin › Updates); by hand: `curl -fsSL https://updates.posternmail.app/install \| sudo sh -s -- --update`, or `docker compose pull && docker compose up -d` |
:::
::: os debian fedora raspi
| | |
|---|---|
| Binary | `/usr/local/bin/postern-hub` (installer); `/usr/bin/postern-hub` from the `.deb`/`.rpm` |
| Service | `/etc/systemd/system/postern-hub.service` (installer, with the self-update units from `deploy/systemd/`) |
| Variables | `/etc/postern/hub.env`, root:postern, mode 0640, one `KEY=value` per line, no inline comments |
| Data, key | `/var/lib/postern`, `/var/lib/postern-key/hub.key` (user `postern`, mode 0700) |
| Run a command | `sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec /usr/local/bin/postern-hub <command>'` |
| Apply changes | `sudo systemctl restart postern-hub` |
| Logs | `sudo journalctl -u postern-hub -f` |
| Upgrade | automatic (Settings › Admin › Updates); by hand: `curl -fsSL https://updates.posternmail.app/install \| sudo sh -s -- --update`. A `.deb`/`.rpm` install: install the new package. |
:::
::: os windows
| | |
|---|---|
| Install | In PowerShell as administrator: `irm https://updates.posternmail.app/install.ps1 -OutFile install.ps1`, read it, then `.\install.ps1` (wizard) or `.\install.ps1 -Yes -Access lan\|domain\|proxy\|tailscale\|cloudflare [-Domain NAME]`. Parameters: [Setup on Windows](setup-windows.md#installing-without-questions) |
| Binary | `C:\Program Files\Postern Hub\postern-hub.exe` |
| Services | `PosternHub` (the Hub, account `NT SERVICE\PosternHub`) and `PosternHubUpdate` (the update helper, LocalSystem, starts only to install an update) |
| Variables | `C:\ProgramData\Postern\Hub\hub.env`, one `KEY=value` per line, no inline comments; only SYSTEM, Administrators and the Hub's account can open the folder |
| Data, key | `C:\ProgramData\Postern\Hub\data`, `C:\ProgramData\Postern\Hub\key\hub.key` |
| Run a command | In PowerShell as administrator: `& "C:\Program Files\Postern Hub\postern-hub.exe" <command>` (it reads `hub.env` by itself) |
| Apply changes | `Restart-Service PosternHub` |
| Logs | `Get-Content C:\ProgramData\Postern\Hub\logs\hub.log -Wait -Tail 50` (rotated at 20 MB; the update helper writes `update.log`, a crash at start `hub-crash.log`) |
| Upgrade | automatic (Settings › Admin › Updates); by hand: `& ([scriptblock]::Create((irm https://updates.posternmail.app/install.ps1))) -Update` |
:::
::: os desktop
| | |
|---|---|
| What it is | The Linux app's **No server? Run a Hub on this computer**. Runs only while the app is open, on `127.0.0.1` only. The Mac and Windows apps have no built-in Hub. |
| Install | The `.deb` or AppImage from https://posternmail.app/download/ (it bundles the Hub). |
| Data, key | `hub-data/` and `hub-key/hub.key` in `~/.config/Postern` |
| Logs | `logs/hub.log` in `~/.config/Postern` |
| Configuration | None; the app manages the Hub. Other devices cannot reach it. |
:::

## Steps for a new Hub

1. Ask the person: is this the right machine, how will devices reach the Hub (Tailscale, a
   domain with a reverse proxy, Cloudflare Tunnel, LAN only), and which mailboxes they plan to
   connect.
2. Follow the [setup guide](setup.md): download the installer, show it to the person, run it
   (with the options for their answers and `--yes`, or interactively). Run every **Check** and
   stop at the first one that fails.
3. Set up access with the matching page under [Reaching your Hub](reach.md). Set
   `POSTERN_PUBLIC_URL` to the exact address the person will type, without a trailing slash.
   Set `POSTERN_TRUST_PROXY=true` only when a proxy (Caddy, nginx, Traefik, `tailscale serve`,
   `cloudflared`) is the only way in.
4. Run `postern-hub doctor` (see above for how) and fix what it reports.
5. Hand over: the address, how to get the setup code, the reminder to back up the master key,
   and the next steps (passkey or two-step verification, mailboxes, pairing the phone).

## Rules

Always:

- verify every download against its published checksum or signature before unpacking or
  running it (the installer checks the Hub's signature itself);
- keep the Hub on `127.0.0.1` behind HTTPS (Tailscale, a reverse proxy or Cloudflare) unless
  the person chose LAN only;
- keep the master key file outside the data folder, and tell the person to back it up
  separately;
- use `sudo` only for the steps that need root (installing files, managing the service);
- show the person what you are about to change in `/etc/postern/hub.env`, `.env`,
  `compose.override.yaml` or, on Windows, `C:\ProgramData\Postern\Hub\hub.env` before you change it.

Never:

- publish port 8080 (or `POSTERN_LISTEN`/`POSTERN_BIND`) on a public address, forward it on a
  router, or turn on `tailscale funnel` unless the person asks for it and understands it;
- print, paste into chat, log or commit any secret listed above; refer to files by path instead;
- skip TLS or checksum verification, pipe an unread script into a shell, or install toolchains
  from unofficial sources;
- set `POSTERN_DEV`, run `postern-hub keygen --force` or `rotate-key` without being asked, or
  delete the data folder, the key folder or the Docker volumes;
- create the admin account, choose passwords, or handle mailbox passwords, app passwords or
  OAuth client secrets for the person;
- disable SELinux, AppArmor or the firewall to make something work.

## Verifying a running Hub

::: os docker
```sh
cd /opt/postern
sudo docker compose ps
curl -fsS http://127.0.0.1:8080/api/v1/info
sudo docker compose exec hub postern-hub doctor
```
:::
::: os debian fedora raspi
```sh
systemctl is-active postern-hub
curl -fsS http://127.0.0.1:8080/api/v1/info
sudo -u postern sh -c 'set -a; . /etc/postern/hub.env; exec /usr/local/bin/postern-hub doctor'
```
:::
::: os windows
```powershell
Get-Service PosternHub
curl.exe -fsS http://127.0.0.1:8080/api/v1/info
& "C:\Program Files\Postern Hub\postern-hub.exe" doctor
```
:::
::: os desktop
Open the app; it reports problems with the built-in Hub itself. `logs/hub.log` in the app data
folder has the details.
:::

From another device, open `POSTERN_PUBLIC_URL` in a browser: the setup page or the sign-in page
must load over HTTPS without a certificate warning (unless the person chose LAN only).

## Where to look when something fails

| Problem | Page |
|---|---|
| Error messages, by symptom | [Troubleshooting](troubleshooting.md) |
| What `doctor` reports | [Doctor](admin/doctor.md) |
| A variable or its default | [Configuration](configuration.md) |
| A command or flag | [Command line](reference/cli.md) |
| Files, ports, owners | [Ports and paths](reference/ports-and-paths.md) |
| Proxy, HTTPS, Tailscale, Cloudflare | [Reaching your Hub](reach.md) |
