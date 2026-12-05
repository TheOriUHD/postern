# Any IMAP/SMTP server

Postern works with any standard IMAP and SMTP server: your hosting provider, your company's
server, a Dovecot box at home, mailbox.org, Posteo, GMX and many more.

## Add the mailbox

1. **Settings → Mailboxes → Add mailbox** and enter your email address.
2. The Hub tries to find the server settings automatically (see below). Check them, enter your
   password (or app password), and click **Connect**.
3. The Hub tests IMAP and SMTP before saving. If it can't sign in, it tells you which part
   failed.

## Autodiscovery

The Hub looks for settings in this order and uses the first match:

1. **Mozilla ISPDB / autoconfig** (the database Thunderbird uses, plus your domain's own
   `autoconfig` file);
2. **Microsoft Autodiscover**;
3. **DNS SRV records** (RFC 6186: `_imaps._tcp`, `_submission._tcp`, ...);
4. **MX heuristics** (for example, if your MX points to a known provider);
5. **manual entry**.

For a few big providers it recommends a better adapter (Gmail API, Microsoft Graph, JMAP)
and links to the provider's app-password page.

As a safeguard against server-side request forgery, autodiscovery doesn't probe private or
loopback network addresses. For a server on your LAN, enter the settings manually.

## Manual settings

| Field | Typical values |
|---|---|
| IMAP host / port | `imap.example.com`, **993** with TLS, or 143 with STARTTLS |
| SMTP host / port | `smtp.example.com`, **465** with TLS, or **587** with STARTTLS |
| Security | `TLS` (implicit TLS), `STARTTLS`, or `None` |
| Username | Usually your full email address. Defaults to it. |
| Password | Your password or an app password |

Prefer TLS or STARTTLS. `None` sends your password in clear text and should only be used for
local test servers.

### Self-signed certificates

For a server you run yourself with a self-signed certificate, enable **Allow invalid
certificate** for IMAP and/or SMTP. The Hub then skips certificate verification for that
server (`insecureSkipVerify`).

Only do this for servers on a network you trust. Without verification, anyone in the network
path can impersonate the server and capture your password. A better fix is a real certificate
(for example from Let's Encrypt).

## What to expect

- **Inbox:** instant updates through IMAP IDLE.
- **Other folders:** polled.
- **Efficient sync** with CONDSTORE/QRESYNC when the server supports them.
- **Folders** such as Sent, Drafts, Archive and Trash are recognized from the server's
  special-use flags, with sensible fallbacks by name.
- **Threads** are built with the JWZ threading algorithm, and conversations that span your
  mailboxes are merged.
- **Tags** map to IMAP keywords where the server allows them.

## Not supported

- **Proton Mail:** only works through Proton's local Bridge, which is out of scope.
- **POP3** and **Exchange Web Services (EWS)**.

## Troubleshooting

| Problem | Fix |
|---|---|
| "Authentication failed" | Check username and password. Many providers require an app password when 2FA is on. |
| Certificate error | The server's certificate doesn't match the host name or is self-signed. Use the host name from the certificate, or see *Self-signed certificates*. |
| Connection timeout | Wrong port or security setting, or a firewall blocks the Hub. Test from the Hub machine: `openssl s_client -connect imap.example.com:993`. |
| Sending fails, receiving works | Check the SMTP port/security pair: 465 = TLS, 587 = STARTTLS. Some servers need a different SMTP username. |
