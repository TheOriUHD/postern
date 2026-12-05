# Microsoft 365 and Outlook.com

Covers Outlook.com, Hotmail, Live and MSN addresses, and work or school accounts on
Microsoft 365. The Hub talks to Microsoft through **Microsoft Graph**. (Microsoft requires
OAuth for these accounts; basic-auth IMAP doesn't work, and Exchange Web Services is being
retired, so Postern doesn't use it.)

## How sign-in works

Microsoft mailboxes use the **device code flow**: the Hub asks Microsoft for a short code, you
enter it on Microsoft's website, and the Hub receives the tokens. No redirect URI is involved,
so it **works behind NAT and without a public URL**.

1. **Settings → Mailboxes → Add mailbox**, enter your Microsoft address.
2. Postern shows a code (like `F4K9-QX2M`) and a link to <https://microsoft.com/devicelogin>.
3. Open the link on any device, enter the code, sign in and accept the permissions.
4. Back in Postern the mailbox appears and starts syncing.

The tokens stay on your Hub. The device where you entered the code never sees them.

## Do I need my own app registration?

The Hub needs a Microsoft **client ID** for this flow. Whether official releases ship with a
project-provided public client is still being verified. If your release includes one, you can
skip this section. If Postern says Microsoft sign-in isn't configured, or your organization
blocks apps from unverified publishers, register your own. It's free and takes a few minutes.

## Register your own Entra app

1. Go to <https://entra.microsoft.com/> (any Microsoft account can create app registrations;
   personal accounts get a default directory) → **Applications → App registrations → New
   registration**.
2. **Name:** `Postern Hub`.
3. **Supported account types:**
   - *Accounts in any organizational directory and personal Microsoft accounts* for a mix of
     Outlook.com and work accounts (use tenant `common`);
   - *Personal Microsoft accounts only* for Outlook.com only (tenant `consumers`);
   - *Accounts in this organizational directory only* for just your company (tenant = your
     tenant ID or domain).
4. **Redirect URI:** leave empty. Click **Register**.
5. **Authentication → Advanced settings → Allow public client flows → Yes.** Save.
   Without this, the device code flow fails.
6. **API permissions → Add a permission → Microsoft Graph → Delegated permissions**, add:

   | Permission | Why |
   |---|---|
   | `Mail.ReadWrite` | Read mail, move, flag, delete, manage folders and drafts |
   | `Mail.Send` | Send mail |
   | `offline_access` | Keep syncing without signing in again (refresh tokens) |
   | `User.Read` | Read your address and name |

   In an organization, an admin can click **Grant admin consent** so users aren't asked.
7. On **Overview**, copy the **Application (client) ID**. No client secret is needed: this is a
   public client.

### Give the client to your Hub

Either:

- **Admin panel:** **Admin → Providers → Microsoft**, paste the client ID and pick the tenant.
- **Environment:**

  ```sh
  POSTERN_MICROSOFT_CLIENT_ID=00000000-0000-0000-0000-000000000000
  POSTERN_MICROSOFT_TENANT=common     # common | organizations | consumers | <tenant id or domain>
  ```

  and restart the Hub.

The tenant must fit the account types you chose: `common` accepts both personal and work
accounts, `organizations` only work/school, `consumers` only personal, and a tenant ID only
that organization.

## Sync

The Hub uses Graph delta queries with adaptive polling, so it works without a public URL.

## Troubleshooting

| Error | Fix |
|---|---|
| `AADSTS7000218` (client_assertion or client_secret required) | **Allow public client flows** is off. Turn it on (step 5). |
| `AADSTS700016` (application not found in the directory) | Wrong tenant, or the account type isn't allowed by the registration. Check step 3 and `POSTERN_MICROSOFT_TENANT`. |
| `AADSTS50020` (user account doesn't exist in tenant) | You used a single-tenant registration with an outside account. Use `common`. |
| "Need admin approval" | Your organization blocks user consent. Ask an admin to grant consent for the app (step 6). |
| Code expired | Codes are valid for a few minutes. Start again. |
| Mailbox shows "auth error" | Your password changed or access was revoked. Reconnect the mailbox. |

To disconnect, remove the mailbox in Postern. You can also remove the app at
<https://account.live.com/consent/Manage> (personal) or <https://myapps.microsoft.com> (work).
