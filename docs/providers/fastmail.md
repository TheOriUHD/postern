# Fastmail

Fastmail supports two ways in:

| | API token (JMAP) | App password (IMAP) |
|---|---|---|
| Protocol | JMAP, Fastmail's modern API | IMAP + SMTP |
| Live updates | Instant (JMAP push) for all folders | Instant for the inbox (IDLE), polling for others |
| Recommended | **Yes** | If you prefer IMAP |

## Option A: API token (JMAP)

1. In Fastmail, open **Settings → Privacy & Security → Integrations → API tokens** and click
   **Manage** → **New API token**.
2. Name it `Postern Hub`. Give it access to:
   - **Email** (read and write, not read-only), and
   - **Email submission** (to send mail).
3. Copy the token. Fastmail shows it only once.
4. In Postern: **Settings → Mailboxes → Add mailbox**, enter your Fastmail address, choose
   **API token** and paste it.

The Hub uses the JMAP session URL `https://api.fastmail.com/jmap/session`. Add your aliases
under **Settings → Identities** to send from them.

## Option B: App password (IMAP)

1. **Settings → Privacy & Security → Integrations → App passwords → New app password.**
2. Name it `Postern Hub` and choose access **Mail (IMAP/POP/SMTP)**. Copy the password.
3. In Postern: **Settings → Mailboxes → Add mailbox**, choose **App password**.

| | Host | Port | Security |
|---|---|---|---|
| IMAP | `imap.fastmail.com` | 993 | TLS |
| SMTP | `smtp.fastmail.com` | 465 | TLS |

Username: your full Fastmail address.

## Notes

- Custom domains on Fastmail work the same way; sign in with your Fastmail login address.
- To disconnect, remove the mailbox in Postern and delete the token or app password in
  Fastmail's settings.
