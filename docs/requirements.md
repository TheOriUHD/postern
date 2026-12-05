---
description: What you need to run a Postern Hub and the apps today: the server, its hardware, network and clock, the tools to build from source, and what each app needs.
---

# Requirements

What you need before the [setup guide](setup.md). The short version: a Linux machine that stays
on, a way for your devices to reach it, and, until releases exist, the tools to build Postern
from source.

## The Hub's machine

| | |
|---|---|
| **System** | Linux on amd64 (x86-64) or arm64 (aarch64). This is the supported server platform. The Hub also builds for macOS and Windows (the desktop app uses that for its built-in Hub), but those are not supported as servers. |
| **Init system** | systemd, for the Debian, Ubuntu, Fedora, RHEL and Raspberry Pi OS installs. Any Linux with Docker Engine 23 or newer and the Compose plugin for the Docker install. |
| **Hardware** | A Raspberry Pi 4 or 5 is enough for a household. The design target is about 5 people and 20 mailboxes in roughly 150 MB of RAM; that is a goal, not a measurement. Building from source needs more: at least 2 GB of RAM, 4 GB on a Pi. |
| **Disk** | Depends on how much mail is cached. Bodies of mail newer than 30 days are fetched ahead (`POSTERN_BODY_CACHE_DAYS`), older ones on demand. While you use the web app the Hub keeps a full copy of your mail. A few GB is plenty for most people; backups need room too. Prefer an SSD over an SD card. |
| **Network** | Outbound connections to your mail providers (IMAP, SMTP, HTTPS). No inbound port is needed for mail, so the Hub works behind NAT and CGNAT. |
| **Clock** | Accurate time (NTP). Two-step codes, TLS certificates and schedules depend on it. |
| **Always on** | Rules, snoozes, follow-ups, scheduled sends and push notifications only happen while the Hub runs. |

## Reaching the Hub

Your devices need some way to reach the Hub. The Hub listens on `127.0.0.1:8080` by default
and should never be published on the internet over plain HTTP. One of:

- **Tailscale** on the Hub and your devices (recommended, free for personal use);
- a **domain** you control and a reverse proxy (Caddy, nginx or Traefik) with ports 80 and 443
  open, for a public HTTPS address;
- a **Cloudflare** account and a domain on Cloudflare, for Cloudflare Tunnel;
- your **home network** only.

Passkeys, signing in with Google for Gmail, and Microsoft's browser sign-in need HTTPS (or
`localhost`). See [Reaching your Hub](reach.md).

## Building from source

No releases are published yet, so today you build Postern yourself. The setup guide installs
the tools for you, step by step.

| Install method | You need |
|---|---|
| Docker Compose | Docker Engine 23 or newer (BuildKit), the Compose plugin and Git. The image build brings its own Node.js and Go. |
| Debian, Ubuntu, Fedora, RHEL, Raspberry Pi OS | Git, Go 1.27 or newer, Node.js 24 or newer and pnpm 11 (through Corepack). |
| Desktop app with its built-in Hub | The same, on macOS, Windows (with Git Bash) or Linux. |

The exact versions come from `hub/go.mod` (Go) and `package.json` (Node.js and pnpm). See
[Build from source and development](development.md).

## Mailboxes

Any mailbox you can reach over IMAP and SMTP works, plus Gmail and Microsoft 365 through their
APIs and Fastmail through JMAP. Some providers need preparation:

| Provider | You need |
|---|---|
| Gmail, Google Workspace | 2-Step Verification and an app password, or your own Google Cloud OAuth client |
| Microsoft 365, Outlook.com | Your own app registration in Microsoft Entra (free) |
| iCloud, Yahoo, AOL | 2-factor authentication and an app-specific password |
| Fastmail | An API token or an app password |

Details per provider: [Connect mailboxes](providers.md).

## The apps

| App | Needs |
|---|---|
| Web | A current browser. Served by your Hub. |
| Desktop | macOS, Windows or Linux. Built from source for now (no signed installers yet). |
| iOS | Being prepared for the App Store. Until then, built from source with Xcode. |
| Android | Built from source. |

See [Apps](apps.md).

## Push notifications on phones

Optional. Phones get notifications through a push relay that holds the Apple and Google push
credentials for the app build. No official relay is available yet; running your own needs an
Apple Developer account (iOS) or a Firebase project (Android). See [How push works](relay.md).
