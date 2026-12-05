# Google Workspace

Workspace accounts work like [personal Gmail](gmail.md), with one big advantage: if you
administer the Workspace, your own OAuth client can be an **Internal** app. Internal apps need
no verification, show no warning, have no 100-user cap and don't expire tokens.

| Path | When |
|---|---|
| **Internal OAuth app** (recommended) | You are (or can ask) the Workspace admin. |
| **App password** | Your admin allows app passwords and you have 2-Step Verification on. |
| **External OAuth app** | You also need personal Gmail accounts on the same Hub (see below). |

## Option A: Internal OAuth app

Follow [Gmail → Option B](gmail.md#option-b-your-own-google-oauth-client) with these changes:

1. Create the Google Cloud project **inside your Workspace organization** (sign in to the
   Cloud console with your Workspace account and pick the organization).
2. On the consent screen, choose user type **Internal**. There is no Testing/Production step
   and no verification for Internal apps.
3. Add the scope `https://mail.google.com/`, create a **Web application** client with the
   redirect URI `{POSTERN_PUBLIC_URL}/api/v1/oauth/callback/google`, and enter the client in
   **Admin → Providers → Google** or via `POSTERN_GOOGLE_CLIENT_ID` / `POSTERN_GOOGLE_CLIENT_SECRET`.

Only accounts in your organization can use an Internal app.

If your organization restricts third-party apps, mark the client as trusted:
**Google Admin console → Security → Access and data control → API controls → Manage
Third-Party App Access → Add app → OAuth App Name Or Client ID**, then set it to **Trusted**.

## Option B: App password

1. Your admin must allow it. In the Google Admin console, 2-Step Verification has to be
   allowed for users; some organizations disable app passwords entirely.
2. Turn on 2-Step Verification for your account and create an app password at
   <https://myaccount.google.com/apppasswords>.
3. In Postern: **Settings → Mailboxes → Add mailbox**, enter your work address, choose
   **App password**. Servers: `imap.gmail.com:993` (TLS) and `smtp.gmail.com:465` (TLS),
   username = your full address.

## Personal Gmail and Workspace on the same Hub

A Hub has **one** Google OAuth client. An Internal app only accepts accounts from its own
organization, so it can't connect personal `@gmail.com` accounts. Options:

- use the Internal app for Workspace and **app passwords** for personal Gmail, or
- use an **External, In production** app for everyone (the 100-user cap and unverified warning
  apply; see [gmail.md](gmail.md#limits)).

## Troubleshooting

| Problem | Fix |
|---|---|
| "This app is blocked" / "Access blocked: admin_policy_enforced" | Mark the client as Trusted in API controls (above). |
| `org_internal` error | You're signing in with an account outside the app's organization. |
| App password option missing | Your admin disabled app passwords, or 2-Step Verification is off. |
