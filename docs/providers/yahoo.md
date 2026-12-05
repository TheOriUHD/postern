# Yahoo Mail and AOL

Yahoo and AOL work over IMAP with an **app password**. (Yahoo only offers OAuth to companies
with a commercial agreement, so Postern doesn't use it.)

## 1. Create an app password

1. Sign in at <https://login.yahoo.com/account/security> (AOL:
   <https://login.aol.com/account/security>).
2. Click **Generate app password** (or **Manage app passwords**). If you don't see it, turn on
   **two-step verification** first.
3. Name it `Postern Hub`, click **Generate** and copy the password.

## 2. Add the mailbox

**Settings → Mailboxes → Add mailbox**, enter your address, choose **App password** and paste
it. The Hub fills in the servers:

| | Yahoo | AOL | Port | Security |
|---|---|---|---|---|
| IMAP | `imap.mail.yahoo.com` | `imap.aol.com` | 993 | TLS |
| SMTP | `smtp.mail.yahoo.com` | `smtp.aol.com` | 465 | TLS |

Username: your full email address.

## Notes

- New mail in the inbox arrives instantly via IMAP IDLE; other folders are polled.
- If you see "auth error" after changing your Yahoo password, create a new app password and
  reconnect the mailbox.
- Revoke the app password on the same security page when you stop using Postern.
