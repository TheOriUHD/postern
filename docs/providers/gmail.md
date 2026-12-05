# Gmail (personal accounts)

There are two ways to connect a personal Gmail account:

| | App password (IMAP) | Your own Google OAuth client (Gmail API) |
|---|---|---|
| Setup time | 2 minutes | 15 minutes, once per Hub |
| Needs | 2-Step Verification | A Google Cloud project, an HTTPS Hub URL (or `localhost`) |
| Sync | IMAP with Gmail's labels and threads (`X-GM-*` extensions) | Gmail API |
| Good for | Most people | Accounts where app passwords aren't available, or if you prefer OAuth |

Start with the app password. You can switch later.

> The project deliberately ships **no shared Google OAuth app**. A shared app would route
> everyone's tokens through one client and make the project subject to Google's server-side
> security audit. Each Hub uses its own client, as personal use.

---

## Option A: App password

1. **Turn on 2-Step Verification** for your Google Account:
   <https://myaccount.google.com/signinoptions/twosv>.
2. **Create an app password:** go to <https://myaccount.google.com/apppasswords>, enter a
   name such as `Postern Hub` and click **Create**. Copy the 16-character password (spaces
   don't matter).
3. **Add the mailbox:** in Postern open **Settings → Mailboxes → Add mailbox**, enter your
   Gmail address, choose **App password** and paste it.

The Hub fills in the servers for you:

| | Host | Port | Security |
|---|---|---|---|
| IMAP | `imap.gmail.com` | 993 | TLS |
| SMTP | `smtp.gmail.com` | 465 | TLS |

Username: your full Gmail address.

App passwords are **not available** when your account uses Advanced Protection, when
2-Step Verification is set up only with security keys, or for some work and school accounts.
Use Option B then.

If you change your Google password, Google revokes all app passwords. Create a new one and
update it under **Settings → Mailboxes → (mailbox) → Reconnect**.

---

## Option B: Your own Google OAuth client

You create a small "app" in Google Cloud that only your Hub uses. It stays unverified, which is
fine for personal use.

**Before you start**, your Hub needs a URL that the browser can reach over **HTTPS**, or
`http://localhost`. It doesn't have to be reachable from the internet: a Tailscale
`https://<machine>.<tailnet>.ts.net` URL works. Set it as `POSTERN_PUBLIC_URL`. Google doesn't
accept plain `http://` (except localhost) or raw IP addresses.

### 1. Create a project and enable the Gmail API

1. Open <https://console.cloud.google.com/> and create a project, e.g. `Postern Hub`.
2. Go to **APIs & Services → Library**, search for **Gmail API** and click **Enable**.

### 2. Configure the consent screen

Open **Google Auth Platform** (formerly "OAuth consent screen"):

1. **Branding:** app name (e.g. `Postern Hub`), your email as support and developer contact.
2. **Audience:** user type **External**.
3. **Audience → Publishing status:** click **Publish app** so it shows **In production**.
   Unverified is fine for personal use (up to 100 users): you do not need to submit the app
   for verification. **Don't leave it in "Testing"** and don't add test users instead: in
   Testing mode Google expires refresh tokens after **7 days**, so every Gmail mailbox
   connected that way asks you to sign in again each week.
4. **Data Access → Add or remove scopes:** add `https://mail.google.com/` (you can paste it under
   "Manually add scopes"). This is the full-access Gmail scope that IMAP-equivalent sync and
   sending need. Save.

### 3. Create the OAuth client

1. **Clients → Create client.**
2. Application type: **Web application**. Name: `Postern Hub`.
3. **Authorized redirect URIs → Add URI:**

   ```
   {POSTERN_PUBLIC_URL}/api/v1/oauth/callback/google
   ```

   For example `https://mail.example.com/api/v1/oauth/callback/google`, or for local testing
   `http://localhost:8080/api/v1/oauth/callback/google`. It must match exactly: scheme, host,
   port, path, no trailing slash. The Hub's admin panel shows the exact value to copy.
4. Click **Create** and copy the **Client ID** and **Client secret**. Download the JSON too:
   Google may not show the secret again.

### 4. Give the client to your Hub

Either:

- **Admin panel:** **Admin → Providers → Google**, paste the client ID and secret, save.
  The secret is stored encrypted in the Hub. Or
- **Environment:** set `POSTERN_GOOGLE_CLIENT_ID` and `POSTERN_GOOGLE_CLIENT_SECRET` and restart the Hub.

### 5. Add your Gmail account

1. **Settings → Mailboxes → Add mailbox**, choose **Google**, enter your address and click **Sign in with Google**.
2. Google warns **"Google hasn't verified this app"**. That's expected: it's your own app.
   Click **Advanced → Go to Postern Hub (unsafe)**.
3. Allow access. You're sent back to Postern and the mailbox starts syncing.

Repeat for each Gmail account. Family members on the same Hub use the same client.

### Limits

- An unverified app can be authorized by at most **100 users** over its lifetime. That's plenty
  for a household; a larger organization should use
  [Google Workspace with an Internal app](google-workspace.md).
- Each person sees the unverified-app warning once, when they connect.
- Changes are picked up by adaptive polling of the Gmail history (faster while an app is open).

### Troubleshooting

| Error | Fix |
|---|---|
| `redirect_uri_mismatch` | The redirect URI in Google doesn't exactly match `{POSTERN_PUBLIC_URL}/api/v1/oauth/callback/google`. Check scheme, port and `POSTERN_PUBLIC_URL`. |
| `access_denied` / "app is being tested" | The app is still in **Testing** and you aren't a test user. Publish it (**In production**). |
| Mailbox goes to "auth error" after a week | The app was in Testing when you connected. Publish it, then reconnect the mailbox. |
| "Google sign-in isn't configured" in Postern | No client ID on this Hub. Do step 4. |
| "This app is blocked" | A Workspace admin blocks unverified apps. See [google-workspace.md](google-workspace.md). |

To disconnect, remove the mailbox in Postern. You can also revoke access at
<https://myaccount.google.com/permissions>.
