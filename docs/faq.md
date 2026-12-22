---
description: Short answers to the questions people ask most about Postern, the Hub, mail storage, providers, the license, apps, push and privacy, with links to the details.
sidebar: FAQ
---

# Frequently asked questions

Short answers, each with a link to the page that has the details. If your question is about an
error message, look in [Troubleshooting](troubleshooting.md) first.

## The basics

### Is Postern a mail server?

No. Postern is a mail client with a server part, the Hub. It hosts no addresses and receives no
mail over SMTP. Your addresses and your mail stay at Gmail, Outlook, iCloud, Fastmail or your own
mail server, and Postern connects to them. See [How it works](how-it-works.md).

### Do I need the Hub?

Yes. The Hub holds your account, your mailbox sign-ins (encrypted), your settings and rules, and
it is what signs in new devices, runs the web app and sends push notifications. If you have no
server, the Linux app can run a Hub on your own computer ("No server? Run a Hub on this
computer"), but that Hub only serves that computer. See [Set up Postern](setup.md).

### What happens when my Hub is down?

The desktop and phone apps keep working, including sending, because they connect to your mail
providers directly and keep their own copy of your mail. They show that the Hub cannot be
reached and send their changes when it is back. What needs the Hub: the web app, signing in a new
device, push to a sleeping phone, rules, snooze wake-ups and scheduled sends that the Hub runs.
See [Offline and direct mode](apps/offline.md).

### Does the Hub store my mail?

Partly. It watches your inboxes for new mail (for notifications and rules) and keeps what it
needs for that. A full copy of your mail is kept only while you use the web or Apple Watch app: up to date
for 7 days after your last use, deleted after `POSTERN_HUB_MAIL_COPY_DAYS` (30 by default), or kept for
good if you switch on "Keep a full copy of my mail on my Hub". Everything is encrypted in one
data folder on your machine. See [Configuration](configuration.md) and
[Encryption](security/encryption.md).

### What is the difference between "connected directly" and "through your Hub"?

Desktop and phone apps normally fetch mail straight from your providers and keep their own copy
on the device ("direct mode"). The web app cannot reach mail servers from a browser, so it works
through the Hub, which then keeps a copy for it. The Linux app can also work through the Hub
(the option "Don't keep mail on this computer" when you connect), which keeps no mail on the
computer but needs the Hub to be reachable. See [Apps](apps.md) and
[Offline and direct mode](apps/offline.md).

### Why the name Postern?

A postern is a small private gate in a castle wall. The project
was called MailClient before; existing installs keep working, see
[Moving from MailClient](migrating-from-mailclient.md).

## Running the Hub

### What does the Hub run on?

Linux on amd64 or arm64: a home server, a NAS that runs Docker, a Raspberry Pi 4 or 5 with
64-bit Raspberry Pi OS, or a VPS. Or Windows Server 2019 or newer, or Windows 10 or 11, as a
Windows service. 32-bit systems are not supported. See [Requirements](requirements.md).

### Can I run the Hub on Windows or macOS?

**Windows, yes.** In PowerShell as administrator,
`irm https://updates.posternmail.app/install.ps1 | iex` installs the Hub as a Windows service
on Windows Server 2019, 2022 or 2025, or Windows 10 or 11. It starts with the machine, runs
without anyone signed in and updates itself. See [Setup on Windows](setup-windows.md).

**macOS, not as a supported server.** Each release also has Hub archives for macOS
(`postern-hub_<version>_darwin_<arch>.tar.gz`), but they are not tested as servers, the
installers don't support Macs, and a Mac sleeps. For a Hub that your phone can use, use a Linux
or Windows machine. To try Postern on one computer without a server, the Linux
app can run a Hub of its own. See [Requirements](requirements.md).

### How much does it need? Is a Raspberry Pi enough?

A Raspberry Pi 4 or 5 is enough for a household. The design target is about 5 users with 20
mailboxes idling under roughly 150 MB of RAM; this is a target, not a measured guarantee for
every setup. Disk use depends on how much mail is cached: message bodies of the last 30 days are
fetched ahead (`POSTERN_BODY_CACHE_DAYS`), older ones on demand. See
[Requirements](requirements.md).

### How many users and mailboxes can one Hub hold?

The Hub sets no limit on the number of users or mailboxes. Each user has their own mailboxes,
settings and encryption key, and the administrator invites people. In practice the limits are
your machine and your providers' connection limits. See [Users](admin/users.md).

### Does the Hub need a public IP address or open ports?

No. The Hub only makes outbound connections to your mail providers and the push relay, so it
works behind a home router and behind CGNAT. Your devices need some way in: Tailscale and
Cloudflare Tunnel need no open ports, a reverse proxy needs 80 and 443. See
[Reaching your Hub](reach.md).

### Where are the installers and Docker images?

- **The Hub:** `curl -fsSL https://updates.posternmail.app/install | sudo sh` installs it with
  Docker or as a systemd service (see the [setup guide](setup.md)); on Windows,
  `irm https://updates.posternmail.app/install.ps1 | iex` installs it as a Windows service (see
  [Setup on Windows](setup-windows.md)). The image is
  `ghcr.io/theoriuhd/postern-hub`. `.deb` and `.rpm` packages and archives are attached to each
  [release on GitHub](https://github.com/TheOriUHD/postern/releases).
- **The Mac, Windows and Linux apps:** on the [download page](https://posternmail.app/download/).
  The Mac app is signed and notarized; the Windows installer isn't code-signed yet.

Building from source is still possible: see [Build from source](development.md).

### Is the iOS app in the App Store? What about Android?

Yes: Postern for iPhone and iPad is [in the App Store](https://apps.apple.com/app/id6843372124),
with an Apple Watch app that comes with it. It gets push notifications through the official
relay once your Hub sets `POSTERN_RELAY_URL=https://relay.posternmail.app`. The Android app is
built from source; it has no Play Store listing, and it has no push until you run your own relay
with your own Firebase project. See [iOS](apps/ios.md) and [Android](apps/android.md).

### How do I update the Hub?

It updates itself if you installed it with the installer, or with Docker and the compose file's
`updater` service: it checks every 10 minutes and installs a new version when it is quiet (turn
it off with **Update automatically** in **Settings › Admin**). A Hub from a `.deb` or `.rpm`
package, or built from source, you update yourself. Each new version migrates the database on
start, after writing a backup. Downgrades are not supported. See [Updates](updates.md) and
[Upgrades](admin/upgrades.md).

## Mail providers

### Can I use Gmail without setting up Google Cloud?

Yes. Turn on two-step verification in your Google account, create an app password and connect
Gmail over IMAP with it. Google sign-in (OAuth) needs your own OAuth client in Google Cloud and
an HTTPS address for the Hub. See [Gmail](providers/gmail.md).

### Which providers work?

Gmail and Google Workspace (IMAP with an app password, or the Gmail API with your own OAuth
client), Microsoft 365 and Outlook.com (Microsoft Graph), iCloud, Yahoo and AOL, Fastmail (JMAP or
IMAP), and any server with IMAP and SMTP. See [Providers](providers.md).

### Does Postern support Exchange on-premises (EWS)?

No. Postern does not speak Exchange Web Services or ActiveSync. Its Microsoft support uses
Microsoft Graph, which covers Microsoft 365 and Outlook.com, not your own Exchange server. If
your Exchange server has IMAP and SMTP turned on, connect it as an IMAP mailbox. See
[Microsoft](providers/microsoft.md) and [IMAP](providers/imap.md).

### Does Postern support PGP or S/MIME?

For received mail, yes: Postern checks OpenPGP and S/MIME signatures and shows a badge next to
the sender (see [Signed messages](using/reading.md#signed-messages)). It can also sign your own mail with S/MIME:
add your certificate once and every device and the web sign with it (see
[Signing your mail](using/compose.md#signing-your-mail)). It can't sign with PGP, encrypt or
decrypt, so encrypted messages can't be read in Postern.

### Does Postern do calendars and contacts?

No calendar and no contact sync (no CalDAV or CardDAV). Postern shows calendar invitations in a
message, with **Going**, **Maybe** and **Can't go**; for Gmail and Outlook mailboxes the answer
also updates the mailbox's own calendar, and the card shows conflicts (see
[Calendar invitations](using/invites.md)). It keeps a list of the people you write
with, for address completion, VIPs, blocked senders and the screener, built from your mail. The
phone apps show photos from the phone's own contacts, which never leave the device. See
[Screener](using/screener.md).

### Can I import or export my mail?

Your mail stays at your providers, so there is nothing to import: connect a mailbox and Postern
reads what is there. To move mail between providers, use your providers' tools. **Settings →
Account → Export settings** downloads a file with your mailboxes (without passwords),
identities, rules, templates and settings. Rules from MailManager can be imported with
`postern-hub import-mailmanager`. See [MailManager import](rules/mailmanager.md).

## License and use

### Can I use Postern for work email?

Yes. The license's Additional Permission lets anyone install, run and use Postern for any purpose,
commercial ones included, to handle their own email. That covers a freelancer, a company running
a Hub for its employees, and using the apps at work. See [License](license.md).

### Can I host Postern for other people?

For family, friends, your own team or your organization's members: yes, invite them to your Hub.
What is not allowed is selling Postern, charging for access to it, or running Hubs for other
people or companies as a hosted or commercial service. When in doubt, ask the licensor. See
[License](license.md).

### Is Postern open source?

It is source-available, not OSI open source. The code is public under the PolyForm Noncommercial
License 1.0.0 with an Additional Permission. You may read, change and share it for
noncommercial purposes. See [License](license.md).

## Push and notifications

### Do I get push notifications without the push relay?

Browsers and the desktop apps do: they use Web Push or a live connection to the Hub, no relay
needed (Web Push needs HTTPS). Phones need the relay for push, because Apple and Google only
accept pushes signed with the app developer's keys. Without it, phones update when the app runs.
The Hub can push to UnifiedPush endpoints, but the Android app does not register one yet. See
[Push relay](relay.md).

### What does the push relay see?

With previews off: the device's push token, a type, IDs and the badge count. With previews on:
also the sender, subject and first words, sealed to your device so that the relay cannot read
them (only a device without a key gets them readable). Never the full message, your mailbox
addresses or credentials. See [What the relay sees](relay/what-it-sees.md) and
[Run your own relay](relay/run-your-own.md).

## Privacy and data

### Does Postern collect telemetry?

No. The Hub and the apps do not phone home. Their traffic goes to your mail providers, your Hub
and, if you use push, the relay. Remote images in mail load through your Hub, so senders do not
see your IP address. The Hub and the desktop apps ask Postern's download server
(`updates.posternmail.app`) for the newest version; the request carries nothing about you or
your mail ([what a check sends](updates.md#what-a-check-sends)). Turn it off with
**Check for updates automatically** in the apps and `POSTERN_UPDATE_FEED=off` on the Hub. See
[Security](security.md).

### Is my data encrypted on the Hub?

Yes. Mailbox sign-ins, message bodies and attachments are encrypted at rest with keys that
belong to each user, protected by the Hub's master key. Keep the master key and the backups
apart, and back up both. See [Encryption](security/encryption.md) and [Backups](admin/backups.md).

### How do I delete everything?

Each user can delete their account in **Settings → Account → Delete account**. That removes the
account, its mailbox sign-ins and settings from the Hub and signs out every device; nothing is
deleted at your mail providers. Scheduled backups still hold the data until they rotate out
(`POSTERN_BACKUP_KEEP`, 7 by default), so delete those too if you promised deletion. To remove
the whole Hub, stop it and delete its data directory, its master key and its backups (with
Docker, the volumes). Remove the apps from your devices to delete their local copies. See
[Backups](admin/backups.md) and [Users](admin/users.md).

### I lost my phone. What now?

On any other signed-in device, open **Settings → Devices** and revoke the phone. Its session ends
at once, and the app wipes its local mail and sign-ins the next time it connects. Then change
the password of your Hub account. See [Pairing](apps/pairing.md).
