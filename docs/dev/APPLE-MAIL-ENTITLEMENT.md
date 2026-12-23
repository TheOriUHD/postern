# Default mail app on iPhone and iPad (`com.apple.developer.mail-client`)

iOS and iPadOS only let an app be chosen under Settings ▸ Apps ▸ Default Mail App when it carries
the **Default Mail Client** managed entitlement. Apple grants it on request. **Requested on
2026-12-08; waiting for Apple's answer** (don't submit it again). Everything else is ready:

- Postern opens `mailto:` links itself (`CFBundleURLSchemes: mailto` in `apps/ios/project.yml`,
  `MailtoLink` in PosternKit), so links work once the system routes them to us.
- It sends mail through the user's own mail servers via the Hub, has a full composer and
  receives mail — Apple's requirements for the entitlement.

The Mac needs no entitlement: System Settings / Mail ▸ Default email reader already lists Postern.

## How it was requested (kept in case Apple asks again)

1. Open Apple's "Default Mail Client Entitlement" request form (developer.apple.com, linked from
   the "Preparing your app to be the default email client" documentation) and sign in with the
   team **WG7XM5NA8P**.
2. Fill in the form with the text below.
3. Once granted: in Certificates, IDs & Profiles ▸ Identifiers ▸ `app.postern` enable
   "Default Mail Client" under Additional Capabilities, regenerate the App Store and development
   profiles, then add to `apps/ios/project.yml` under the Postern target's entitlements:
   `com.apple.developer.mail-client: true`.

### Form text

- **App name:** Postern
- **Bundle ID:** app.postern
- **App Store / TestFlight link:** (the Postern App Store page)
- **Does your app send email to any recipient?** Yes. Users write and send mail to any address
  from their own mailboxes (IMAP/SMTP, Gmail, Microsoft 365 and others).
- **Does your app receive email?** Yes. Postern shows the user's whole mailbox: Inbox, folders,
  search, threads and attachments.
- **How does your app send email?** Through the user's own mail account. The user's Postern Hub
  (self-hosted or Postern+) or the app itself talks SMTP/the provider's API on their behalf; we
  never send from our own domain.
- **Describe your app:**
  > Postern is a full email client for people who use several mailboxes. Accounts are added once
  > on the user's Hub and appear on every device: iPhone, iPad, Mac, Windows and the web. It
  > reads, searches, organises and sends mail from the user's own addresses, with a rich
  > composer, attachments, undo send, send later, snooze and rules. Users want Postern to open
  > when they tap an email address in other apps, instead of Apple Mail, which they don't use.
- **How does your app handle mailto: URLs?** It opens a new message with the recipients,
  Cc/Bcc, subject and body from the link, ready to send from the user's default address.
