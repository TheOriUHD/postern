# Postern documentation

**Run a Hub**

- [Self-hosting](self-hosting.md): install, first run, reachability, HTTPS, backups, upgrades, troubleshooting
- [Configuration](configuration.md): every environment variable and command-line flag
- [Security](security.md): threat model, encryption, operator checklist, verifying releases
- [Migrating from MailClient](migrating-from-mailclient.md): the rename to Postern for existing installs (everything optional)

**Connect mailboxes**

- [Gmail](providers/gmail.md): app password, or your own Google OAuth client
- [Google Workspace](providers/google-workspace.md): Internal OAuth app or app password
- [Microsoft 365 / Outlook.com](providers/microsoft.md): device code sign-in, own Entra app
- [iCloud](providers/icloud.md) · [Yahoo / AOL](providers/yahoo.md) · [Fastmail](providers/fastmail.md)
- [Any IMAP/SMTP server](providers/imap.md)

**Use the apps**

- [Apps](apps.md): web, desktop (including the built-in Hub), mobile pairing
- [Rules](rules.md): conditions and actions, Test mode, limits, the sending queue, captured mail, alerts, moving from MailManager

**Go deeper**

- [Push relay](relay.md): how mobile push works, running your own relay
- [Development](development.md): repo layout, local setup, tests, builds
- [Developer contract](dev/CONTRACT.md): ownership, API conventions, security invariants
