# Postern documentation

The documentation is published at <https://postern.theoriginuhd.de/docs/>, with search and a
selector for how you run the Hub. These Markdown files are its source: every page listed in
[nav.json](nav.json) becomes a page on the website, and the links between them work here on
GitHub too. Start with the [overview](index.md) or the [setup guide](setup.md).

**Start here**

- [Overview](index.md) · [How Postern works](how-it-works.md) · [Requirements](requirements.md)
- [Setup guide](setup.md) · [Set up with an AI agent](setup-with-ai.md)

**Run a Hub**

- [Reaching your Hub](reach.md): Tailscale, reverse proxy, Cloudflare Tunnel, LAN only, HTTPS
- [Administration](admin/admin-panel.md): users, sign-in methods, backups, upgrades, logs, `doctor`
- [Configuration](configuration.md) and the [reference](reference/cli.md): environment variables, commands, ports and paths, HTTP API
- [Security](security.md): threat model, encryption, hardening, mail rendering
- [Push relay](relay.md): how mobile push works, running your own relay
- [Migrating from MailClient](migrating-from-mailclient.md)

**Connect mailboxes**

- [Overview](providers.md) · [Gmail](providers/gmail.md) · [Google Workspace](providers/google-workspace.md) · [Microsoft 365 and Outlook](providers/microsoft.md)
- [iCloud](providers/icloud.md) · [Yahoo and AOL](providers/yahoo.md) · [Fastmail](providers/fastmail.md) · [Any IMAP server](providers/imap.md) · [JMAP](providers/jmap.md)

**Use the apps**

- [Apps](apps.md): web, desktop, iOS, Android, pairing, offline
- [Using Postern](using/inbox.md): inbox, Spaces, search, compose and more
- [Rules](rules.md): conditions and steps, Test mode, the sending queue, captured mail, alerts

**Help and more**

- [Troubleshooting](troubleshooting.md) · [FAQ](faq.md) · [For AI agents](agents.md) · [License](license.md)
- [Development](development.md): repo layout, local setup, tests, builds
- [Developer contract](dev/CONTRACT.md) and other design notes in [dev/](dev/) (GitHub only)

The old single-page [self-hosting guide](self-hosting.md) now points to these pages.
