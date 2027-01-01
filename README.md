<div align="center">

<img src="apps/desktop/assets/icon.svg" alt="Postern" width="96" height="96">

# Postern

**A fast mail client for people with many mailboxes, and a small server you run yourself.**

You install the **Hub** on your own machine: a home server, a NAS, a Raspberry Pi or a VPS. You connect your mailboxes once. The web, macOS, Windows, Linux and iOS apps sign in to *your* Hub and are set up the same way, always in sync.<br>
Your mail and your mailbox passwords never touch project infrastructure.

<br>

[![Status](https://img.shields.io/badge/status-beta-4A4A4A?style=flat-square&labelColor=1F1F1F)](#status)
[![Platforms](https://img.shields.io/badge/apps-Web%20%C2%B7%20macOS%20%C2%B7%20Windows%20%C2%B7%20Linux%20%C2%B7%20iOS-4A4A4A?style=flat-square&labelColor=1F1F1F)](#connect-your-apps)
[![Self-hosted](https://img.shields.io/badge/self--hosted-Docker%20%C2%B7%20binary-4A4A4A?style=flat-square&labelColor=1F1F1F&logo=docker&logoColor=white)](#install)
[![Providers](https://img.shields.io/badge/mail-Gmail%20%C2%B7%20Microsoft%20365%20%C2%B7%20IMAP%20%C2%B7%20JMAP-4A4A4A?style=flat-square&labelColor=1F1F1F)](#connect-your-mailboxes)
[![License](https://img.shields.io/badge/license-PolyForm%20Noncommercial-4A4A4A?style=flat-square&labelColor=1F1F1F)](#license)
[![Telemetry](https://img.shields.io/badge/telemetry-none-4A4A4A?style=flat-square&labelColor=1F1F1F)](#your-data)

<br>

**[Website](https://posternmail.app)** &nbsp;·&nbsp; **[Features](#features)** &nbsp;·&nbsp; **[How it works](#how-it-works)** &nbsp;·&nbsp; **[Install](#install)** &nbsp;·&nbsp; **[Apps](#connect-your-apps)** &nbsp;·&nbsp; **[Mailboxes](#connect-your-mailboxes)** &nbsp;·&nbsp; **[Rules](#rules)** &nbsp;·&nbsp; **[Docs](#documentation)** &nbsp;·&nbsp; **[Development](#development)** &nbsp;·&nbsp; **[FAQ](#faq)**

<br>

<img src="apps/site/public/img/inbox-light.webp" alt="The Postern web app: a unified inbox across several mailboxes with a message open beside it" width="880">

<sub>The unified inbox in the web app.<br>Screenshots show the real interface running on built-in demo data.</sub>

</div>

<br>

> [!WARNING]
> **Postern is in beta.** Features are still missing, behavior changes between versions, and some things break. Keep your mail at your provider; Postern never needs to be the only copy.

## What is Postern?

Postern is a mail client in two parts:

- **The Hub**, one small server program you run yourself. It holds your account, your mailbox sign-ins (encrypted), your settings and rules. It watches your inboxes, sends push notifications and does the work that must happen while your devices are off.
- **The apps**, for the browser, the desktop and the phone. The desktop and phone apps are real mail clients: they talk to Gmail, Outlook or your IMAP server directly and keep their own copy of your mail.

It is not a mail server. It hosts no addresses and receives no SMTP. Your mail stays with your provider.

> **About the project.** Postern is an independent project by one person. It is not affiliated with or endorsed by Google, Microsoft, Apple or any mail provider.

<br>

## Features

### Many mailboxes, one inbox

<table>
<tr>
<td width="60%" valign="top">

<img src="apps/site/public/img/inbox-dark.webp" alt="The unified inbox in dark mode with mailboxes listed in the sidebar" width="100%">

</td>
<td width="40%" valign="top">

- **Unified inbox** across every mailbox, or per *Space* such as "Work" and "Personal".
- **Unified folders**: Sent, Drafts, Archive, Trash, Spam and Starred.
- **Smart From**: a reply goes out from the address the mail was sent to.
- **Split inbox** and a **screener** for first-time senders.
- **Snooze, follow-up reminders, send later, undo send, templates**. Send later and snooze run on the Hub, so your devices can be off.
- **Keyboard first**, with a command palette.
- **One-click unsubscribe**, and a list of all your subscriptions.
- **S/MIME signing**: add your certificate once, and every device and the web sign with it.
- **Fake-mail warnings**: a company's name on a stranger's address, made-up domains and disguised links are marked in the list. Optionally, your own AI provider gives a second opinion.
- **Rows or columns**: the usual list, or a sortable table like in a classic mail program.
- **Signature checks** (OpenPGP and S/MIME), phishing reports and tracking removed from links.

</td>
</tr>
</table>

### Search

<table>
<tr>
<td width="40%" valign="top">

- Search all mail at once, or only one mailbox or folder, such as Sent.
- Operators: `from:`, `to:`, `subject:`, `mailbox:`, `has:attachment`, `larger:` and more.
- One click widens a scoped search to all mail.

</td>
<td width="60%" valign="top">

<img src="apps/site/public/img/search.webp" alt="A search limited to one folder, with an option to search all mail instead" width="100%">

</td>
</tr>
</table>

### Rules

<table>
<tr>
<td width="60%" valign="top">

<img src="apps/site/public/img/rules.webp" alt="The rule builder with conditions, a redirect step in Test mode, and a test against recent mail" width="100%">

</td>
<td width="40%" valign="top">

Rules run on the Hub the moment mail arrives, even when every device is off.

- **Conditions and exceptions**: sender, recipients, subject, body, any header, attachments, size, time of day, replies, automated mail.
- **Steps**: redirect, forward, automatic reply, capture, copy, move, delete, mark, star, color, notify, webhook.
- **Test mode**: a rule records what it would have done. Rules that send mail start in Test mode.
- **Test against recent mail**: see which of your last 50 messages match before you switch a rule on.
- **Activity log with Undo.**

</td>
</tr>
</table>

Rules that send or remove mail are built not to lose it:

| | |
|---|---|
| **A copy first** | Nothing is removed from a mailbox before an encrypted copy is written, read back and checked. |
| **Survives restarts** | Every step of a redirect is recorded. After a crash or a power cut the Hub continues where it stopped. |
| **Retries, then asks** | A failed send is retried after 1 minute, 5 minutes, 30 minutes, 2 hours and 6 hours. Then it waits in the **Sending queue** for you: Retry, Change recipient, Restore to mailbox or Download. |
| **Limits** | Daily limits per rule and per mailbox, a pause after a burst of sends, and guards against mail loops and bounces. |
| **Alerts** | ntfy, Discord or Gotify when sending is paused or something needs you. |

<img src="apps/site/public/img/queue.webp" alt="The Sending queue listing rule mail with its stage, next attempt and actions" width="880">

More in [docs/rules.md](docs/rules.md).

### One sign-in, every device

- One Hub account holds all your mailboxes. A new device is ready in seconds.
- Mailboxes, identities, signatures, rules, tags, templates, drafts and settings sync everywhere.
- One list of signatures, drawn by hand or typed, shared by as many of your addresses as you like.
- Add a phone by scanning a QR code on a device that is already signed in.
- Passkeys, password with TOTP, or single sign-on (OIDC: Authelia, Authentik, Keycloak and others).
- A Hub can hold several users (family, small team) with separate data and keys.

### On the phone

<table>
<tr>
<td width="30%" valign="top">

<img src="apps/site/public/img/phone.webp" alt="The inbox at phone width" width="100%">

</td>
<td width="70%" valign="top">

- **Push notifications** with sender, subject and preview, the sender's photo from your contacts or the company's icon, and Archive and Mark as read buttons.
- **Works without the Hub**: the app keeps its own copy of your mail, still sends when the Hub is unreachable, and syncs when it is back.
- **Contact photos** from the phone's own contacts. They never leave the device.
- Push goes through a small **relay**: the official one for the App Store app, or one you run yourself. With previews on (the default) it passes on sender, subject and the first line; turn previews off and it carries no mail content.

</td>
</tr>
</table>

### Your data

- **No telemetry.** The Hub and the apps do not phone home. The only traffic goes to your mail providers, your Hub and, if you use push, the relay.
- **HTML mail is cleaned** on the Hub and shown in a sandboxed view without scripts. The review is in [docs/dev/mail-rendering-security.md](docs/dev/mail-rendering-security.md).
- **Remote images** load only for senders you know (or never, or always), and always through your Hub, so senders do not see your IP address.
- **Mailbox sign-ins are encrypted at rest** and given only to apps you have approved.
- Details and the threat model: [docs/security.md](docs/security.md).

<br>

## What Postern won't do

- **Host your mail.** It is a client. You need a mailbox at a provider or on your own mail server.
- **Work for commercial resale.** The license does not allow selling it or offering it as a hosted service. See [License](#license).

<br>

## Two ways to run it

- **Your own Hub:** free, on your machine, with every feature.
- **[Postern+](https://posternmail.app/plus/):** we run the same Hub for you. An invite-only beta, free for now.

## How it works

```
   Your devices: real mail clients               Your server (Linux box, NAS, Pi, VPS)
┌───────────────────────────────┐             ┌──────────────────────────────────────────┐
│ Desktop / Mobile app          │  account,   │            Hub (one Go binary)            │
│  ┌─────────────────────────┐  │  settings,  │  accounts · devices · credentials vault  │
│  │ mail engine (same Go    │◀─┼─────────────┤  settings · rules · tags · drafts · marks │
│  │ code as the Hub)        │  │  logins,    │  inbox watcher (instant IMAP IDLE)       │
│  │ local copy of your mail │  │  snoozes…   │  push · send later · snooze wake-ups     │
│  └───────────┬─────────────┘  │             │  web app (+ full mail copy while used)   │
│ Web app ─────┼────────────────┼────────────▶└───────────────┬──────────────────────────┘
└──────────────┼────────────────┘                             │ watches inboxes only
               │ connects directly                            │ (no copy of your mail)
               ▼                                              ▼
     Gmail · Outlook · iCloud · Yahoo · WEB.DE · GMX · any IMAP/SMTP (or JMAP)
```


- **Desktop and mobile apps are real mail clients.** They run the same mail engine as the Hub, connect directly to your providers and keep their own local copy. If the Hub is unreachable they keep working, including sending, and sync changes when it is back.
- **The Hub is your control plane.** You set mailboxes up once; every device gets the sign-ins (encrypted), settings, signatures, tags, rules, templates, drafts and per-message state from it.
- **The Hub watches your inboxes** and pushes "new mail" within seconds. It runs what must happen while your devices are off: rules, snooze wake-ups, follow-up reminders and scheduled sends.
- **The web app** cannot reach mail servers from a browser, so it uses the Hub's engine, as does the Apple Watch app. While you use either, and for a while after, the Hub keeps a full copy of your mail. A setting makes that permanent.
- **The push relay** forwards wake-ups to phones, because Apple and Google only accept pushes signed with the app developer's keys. It is optional.

Design details: [docs/dev/DIRECT-MODE.md](docs/dev/DIRECT-MODE.md).

<br>

## Install

You need a Linux or Windows machine (amd64 or arm64) that stays on. Pick one way. Every way installs a published release; the [setup guide](docs/setup.md) has the details.

### The installer (recommended)

```sh
curl -fsSL https://updates.posternmail.app/install | sudo sh
```

Logged in as root, for example in a Proxmox container that has no `sudo`? Leave out `sudo`.

A short wizard asks whether the Hub runs in Docker or as a systemd service and how your devices reach it, then installs it, checks its signature and starts it. The Hub keeps itself up to date. To read the script first, download it with `curl -fsSLo install.sh https://updates.posternmail.app/install`.

### Windows

On Windows Server 2019 or newer, or Windows 10 and 11, in PowerShell as administrator:

```powershell
irm https://updates.posternmail.app/install.ps1 | iex
```

The same wizard installs the Hub as a Windows service that starts with the machine and updates itself. See [Setup on Windows](docs/setup-windows.md).

### Docker Compose

```sh
mkdir postern && cd postern
curl -fsSLO https://raw.githubusercontent.com/TheOriUHD/postern/main/deploy/docker/compose.yaml
docker compose up -d
```

Open <http://localhost:8080> on the same machine. The setup wizard creates your admin account.

For a public HTTPS address with automatic certificates (Caddy), create a `.env` file next to `compose.yaml`:

```sh
POSTERN_DOMAIN=mail.example.com
POSTERN_PUBLIC_URL=https://mail.example.com
POSTERN_TRUST_PROXY=true
```

Then run `docker compose --profile caddy up -d`.

The image is `ghcr.io/theoriuhd/postern-hub` (amd64 and arm64). The compose file's `updater` service keeps it up to date.

### .deb / .rpm

Download the package for your architecture from the [releases page](https://github.com/TheOriUHD/postern/releases), then:

```sh
sudo apt install ./postern-hub_*.deb     # Debian, Ubuntu, Raspberry Pi OS
sudo dnf install ./postern-hub-*.rpm     # Fedora, RHEL, Rocky, Alma
sudo systemctl enable --now postern-hub
```

Configuration lives in `/etc/postern/hub.env`, data in `/var/lib/postern`. A Hub installed from a package doesn't update itself: install the new package with your package manager.

### Reaching your Hub

By default the Hub only listens on `127.0.0.1:8080`. That is deliberate: do not expose plain HTTP to the internet. Choose how your devices reach it:

| Option | Good for |
|---|---|
| **Tailscale** (recommended) | Most people. Nothing exposed publicly, works everywhere. |
| **Reverse proxy and domain** (Caddy, nginx, Traefik) | A public HTTPS URL, passkeys, Google sign-in. |
| **Cloudflare Tunnel** | No open ports (Cloudflare sits in the path). |
| **LAN only** | A desktop at home. Phones sync only when you are home. |

Step-by-step guides: [docs/reach.md](docs/reach.md).

<br>

## Connect your apps

- **Web:** open your Hub's URL in a browser.
- **Mac, Windows, Linux:** download the app from [posternmail.app/download](https://posternmail.app/download/), enter your Hub URL, sign in. The Mac app is native, signed and notarized (macOS 15 or later); the Windows app is native, with a per-user installer that is not code-signed yet; the Linux app comes as a `.deb` and an AppImage and can run a Hub on your computer if you have no server. All three update themselves. The Mac app is also [on the Mac App Store](https://apps.apple.com/app/id6843372124).
- **iPhone, iPad and Apple Watch:** get Postern [from the App Store](https://apps.apple.com/app/id6843372124) (iOS and iPadOS 26 or later, watchOS 11 or later). Scan the pairing QR code shown in any signed-in app, or type your Hub URL and sign in through the browser. For notifications, set `POSTERN_RELAY_URL=https://relay.posternmail.app` on the Hub.
- **Android (experimental):** you build it from source, and nobody has tested it on a real phone yet. The official relay doesn't push to Android. [Help testing it](docs/apps/android.md) is very welcome.

Details: [docs/apps.md](docs/apps.md).

## Connect your mailboxes

| Provider | Easiest path | Guide |
|---|---|---|
| Gmail | App password (IMAP), or Google sign-in with your own OAuth app | [gmail.md](docs/providers/gmail.md) |
| Google Workspace | App password, or your own Internal OAuth app | [google-workspace.md](docs/providers/google-workspace.md) |
| Microsoft 365 / Outlook.com | Sign in with Microsoft | [microsoft.md](docs/providers/microsoft.md) |
| iCloud | App-specific password | [icloud.md](docs/providers/icloud.md) |
| Yahoo / AOL | App password | [yahoo.md](docs/providers/yahoo.md) |
| Fastmail | API token (JMAP) or app password | [fastmail.md](docs/providers/fastmail.md) |
| WEB.DE / GMX | Password or app password, after switching on IMAP | [webde-gmx.md](docs/providers/webde-gmx.md) |
| Any IMAP/SMTP | Password or app password | [imap.md](docs/providers/imap.md) |

<br>

## Documentation

The full documentation, with search, is at <https://docs.posternmail.app/>. Its source is the [docs/](docs/) folder:

| Doc | What is in it |
|---|---|
| [Setup guide](docs/setup.md) | Install and start the Hub, first account, master key backup |
| [Reaching your Hub](docs/reach.md) | Tailscale, reverse proxy, Cloudflare Tunnel, LAN only, HTTPS |
| [Administration](docs/admin/admin-panel.md) | Users, sign-in methods, backups, upgrades, logs, `doctor` |
| [Configuration](docs/configuration.md) | Every environment variable and flag |
| [Providers](docs/providers.md) | Step-by-step mailbox setup |
| [Apps](docs/apps.md) | Web, desktop, mobile, pairing |
| [Rules](docs/rules.md) | Conditions, steps, Test mode, the queue, captured mail, alerts |
| [Security](docs/security.md) | Threat model, encryption, hardening |
| [Push relay](docs/relay.md) | How mobile push works and how to run your own relay |
| [Development](docs/development.md) | Repo layout, dev setup, tests |
| [Troubleshooting](docs/troubleshooting.md) | Symptoms, causes and fixes |

## Development

```sh
pnpm install
cd hub && go run ./cmd/devmail                              # local test mail server
cd hub && POSTERN_DEV=1 go run ./cmd/hub --data-dir ../data # the Hub on :8080
pnpm --filter @postern/web dev                              # web app with hot reload
```

The Hub and the push relay are Go. The web app is React and TypeScript; the Linux app is Electron around it; the iPhone, iPad and Apple Watch apps are SwiftUI (`apps/ios`, `apps/watch`), and the experimental Android app is Expo (`apps/mobile`), sharing `packages/core` and `packages/protocol`. The Mac app is SwiftUI (`apps/mac`) and the Windows app WinUI 3 in C# (`apps/windows`); like the phone apps, they run the Hub's Go mail engine inside the app. See [docs/development.md](docs/development.md) and [CONTRIBUTING.md](CONTRIBUTING.md).

<br>

## Status

Beta (0.10.x), used daily by its author. What to expect today:

- **Released:** the Hub (installer, Docker image, `.deb`, `.rpm`, archives), the Mac, Windows and Linux apps from [the download page](https://posternmail.app/download/), the iPhone, iPad and Apple Watch apps in the App Store, and the Mac app in the Mac App Store. The Hub and the apps update themselves. Release notes are on the [releases page](https://github.com/TheOriUHD/postern/releases).
- **Works:** the Hub, the web app, the desktop apps, the iOS app, Gmail, Microsoft and IMAP mailboxes, push on iPhone and iPad through the official relay, rules.
- **Experimental:** the Android app, never run on a real phone.
- **Less tested:** JMAP, rules that send through Gmail and Microsoft (run them in Test mode first).
- **Not there yet:** a code-signed Windows installer, a Play Store listing, push on Android through the official relay.

## FAQ

**Is Postern a mail server?**
No. It is a client with a server part. Your addresses and your mail stay at Gmail, Outlook, iCloud, Fastmail or wherever they are now.

**Do I need the Hub?**
Yes, for the web app, for adding devices and for push. The Linux app can run a Hub on your own computer if you have no server.

**What happens when my Hub is down?**
The desktop and phone apps keep working, including sending, because they talk to your providers directly. They sync with the Hub when it is back. The web app and push need the Hub.

**Does the Hub store my mail?**
It keeps recent inbox headers to watch for new mail. It keeps a full copy while you use the web or Apple Watch app, or always if you turn that setting on. Everything is in one data folder on your machine.

**Can I use it for work email?**
Yes. The license's Additional Permission allows running the Hub and the apps for your own mail, including at work. It does not allow selling Postern or hosting it for others for payment.

**Why "Postern"?**
A postern is a small private gate in a castle wall. The project was called MailClient before; see [docs/migrating-from-mailclient.md](docs/migrating-from-mailclient.md).

<br>

## License

Postern is **source-available**, not OSI open source. It uses the [PolyForm Noncommercial License 1.0.0](LICENSE.md) with an **Additional Permission**:

- **Allowed:** running the Hub and the official apps for your own mail, **including work email**.
- **Allowed:** reading, changing and sharing the source for noncommercial purposes.
- **Not allowed:** selling it, sublicensing it, or offering it to others as a hosted or commercial service.

This summary is not legal advice. [LICENSE.md](LICENSE.md) is the binding text. Third-party components keep their own licenses, see [NOTICE](NOTICE).

## Security

Found a vulnerability? Please report it privately. See [SECURITY.md](SECURITY.md).

<div align="center">

<br>

<sub>Postern · a fast mail client for many mailboxes · on a server you run yourself</sub>

</div>
