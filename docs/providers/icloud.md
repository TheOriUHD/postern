# iCloud Mail

iCloud Mail works over IMAP with an **app-specific password**. New mail arrives instantly
through IMAP IDLE.

## 1. Create an app-specific password

1. Your Apple Account needs **two-factor authentication** (it's on for most accounts).
2. Sign in at <https://account.apple.com/> → **Sign-In and Security → App-Specific Passwords**.
3. Click **Generate an app-specific password**, name it `Postern Hub`, and copy it
   (format `abcd-efgh-ijkl-mnop`).

## 2. Add the mailbox

**Settings → Mailboxes → Add mailbox**, enter your iCloud address (`@icloud.com`, `@me.com`
or `@mac.com`), choose **App password** and paste it.

The Hub fills in the servers:

| | Host | Port | Security |
|---|---|---|---|
| IMAP | `imap.mail.me.com` | 993 | TLS |
| SMTP | `smtp.mail.me.com` | 587 | STARTTLS |

Username: your full iCloud Mail address. If IMAP sign-in fails, try only the part before the
`@` as the IMAP username (Apple accepts both for most accounts).

## Notes

- **Your Apple Account email is not always your iCloud Mail address.** If you sign in to Apple
  with, say, a Gmail address, connect the `@icloud.com` address instead.
- **Custom email domains (iCloud+):** connect your `@icloud.com` address, then add the custom
  addresses as identities under **Settings → Identities** so you can send from them.
- Changing your Apple Account password revokes all app-specific passwords. Create a new one and
  reconnect the mailbox.
- You can revoke the password at any time on account.apple.com.
