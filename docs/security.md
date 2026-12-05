# Security

A Hub holds the keys to every mailbox of its users. This page explains what we protect
against, how, and what you should do as an operator.

To report a vulnerability, see [SECURITY.md](../SECURITY.md).

- [Threat model](#threat-model)
- [What is encrypted where](#what-is-encrypted-where)
- [The key file](#the-key-file)
- [Accounts and sessions](#accounts-and-sessions)
- [The web surface](#the-web-surface)
- [Mail content](#mail-content)
- [Push notifications and the relay](#push-notifications-and-the-relay)
- [Apps](#apps)
- [Operator checklist](#operator-checklist)
- [Verifying releases](#verifying-releases)

## Threat model

**What we protect:** your mailbox credentials (passwords, app passwords, OAuth tokens), your
mail (bodies, attachments), your Hub login, and the metadata of who you talk to.

**Main threats:**

| Threat | Main defenses |
|---|---|
| A bug or weak password lets someone into the Hub over the network | Small attack surface, strong login (passkeys, TOTP, OIDC), CSRF protection, no CORS, strict headers, Tailscale-first docs |
| A stolen disk, VM snapshot or backup | Data encrypted with keys from a separate key file; sealed mode |
| A malicious or compromised update | Signed releases, checksums, SBOM, few dependencies, `govulncheck` in CI |
| A stolen or lost device | Apps hold no provider credentials, only a revocable session; remote revoke wipes the cache |
| Hostile email (scripts, trackers, phishing, SSRF) | Sanitizing on the Hub, sandboxed rendering, image proxy, private-address guards |
| The push relay or Apple/Google reading your mail | Content-free pushes by default |

**Out of scope:** an attacker with root on the running Hub (they can read memory, where keys
must live while the Hub runs), a compromised mail provider, and a malicious Hub admin. On a
shared Hub, **the admin can ultimately access other users' data**, because they control the
machine and the key file. Only use a Hub run by someone you trust.

## What is encrypted where

| Data | Where | Protection |
|---|---|---|
| Provider passwords, app passwords, OAuth tokens | `hub.db` | Sealed with the user's data key (AES-256-GCM), bound to the mailbox ID |
| Message bodies, raw messages, attachments, uploads | `<data-dir>/blobs/` | Sealed per user with their data key |
| Per-user data keys | `hub.db` | Wrapped by the master key |
| Hub-wide secrets (Google client secret, VAPID private key, relay secret) | `hub.db` (`secret:*` entries) | Sealed with the master key |
| Master key | key file (`POSTERN_KEY_FILE`) | Separate from the data dir; optionally sealed with a passphrase |
| Headers, subjects, addresses, search index, settings | `hub.db` | Not encrypted at the application level. Use disk encryption (LUKS) if you need it. |
| Hub login passwords | `hub.db` | Argon2id hashes |
| Session tokens | `hub.db` | Only a hash is stored |
| Traffic between apps and Hub | network | TLS when you use HTTPS (Tailscale, proxy or built-in) |

Each user has their own random data key. Deleting a user deletes their wrapped key, which
makes everything encrypted for them unreadable ("crypto-shredding").

Credentials are decrypted only in memory when the Hub talks to the provider, and they are
**never logged**. The web app never receives them. The desktop and phone apps are mail clients
of their own, so each one fetches the sign-ins once from the Hub after you approve the device
(see [apps.md](apps.md)) and keeps them in the operating system's secure storage.

## The key file

The master key is a random 256-bit key in a file, created (mode `0600`) on first start.

- **Keep it outside the data directory** so a copy of the data or a backup alone reveals
  nothing. Packages use `/var/lib/postern-key/hub.key`, Docker uses a separate volume
  mounted at `/key`.
- **Back it up separately** from your data backups, e.g. in a password manager. Without it,
  encrypted data can't be recovered.
- Hub backups (`postern-hub backup` and scheduled backups) never include it.

### Sealed mode

`postern-hub keygen --sealed` creates a key file that is itself encrypted with a passphrase
(Argon2id key derivation). The Hub then needs `POSTERN_KEY_PASSPHRASE` to start. This protects a
stolen key file, as long as the passphrase isn't stored next to it. Pass it via a Docker secret,
a systemd credential, or type it at startup; an env file on the same disk defeats the purpose.

### Rotating the key

`postern-hub rotate-key [--sealed]` creates a new master key and re-encrypts every user
data key and every hub-wide secret with it. Do this if you think the key file was exposed.
Back up the new key file right away.

## Accounts and sessions

- **Passwords** (at least 10 characters) are hashed with **Argon2id**.
- **Second factors:** TOTP with one-time recovery codes, or **passkeys** (WebAuthn, needs
  HTTPS). Hubs can also offer **OIDC** single sign-on.
- **Sessions** use random 32-byte tokens. The Hub stores only a hash, so a leaked database
  can't be used to sign in. Browsers and the desktop app get an `HttpOnly` cookie
  (`mc_session`); mobile apps send a bearer token.
- **Devices:** every signed-in app is a device you can see, rename and revoke. Revoking ends
  its session immediately; the app wipes its local cache the next time it connects.
- **New devices** sign in through the system browser on the Hub's own login page, or are
  approved by QR pairing from a signed-in device (short-lived codes, confirmed on the existing
  device).
- **Security log:** sign-ins, failed sign-ins, pairings, revocations, password and 2FA
  changes, added and removed mailboxes and exports are recorded and visible to the user.
- Changing your password signs out your other sessions.

## The web surface

- **CSRF:** every state-changing `/api/` request must carry the `X-MC-Client` header, which
  browsers can't send cross-origin without a CORS preflight, and the Hub never grants CORS.
  Requests with an `Origin` header must also be same-origin.
- **Headers:** `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
  `X-Frame-Options: DENY`, `Cross-Origin-Opener-Policy: same-origin`, a restrictive
  `Permissions-Policy`, and HSTS over HTTPS.
- **Reverse proxies:** `X-Forwarded-*` headers are ignored unless `POSTERN_TRUST_PROXY` is on.
  Only turn it on when the Hub is reachable solely through the proxy.
- **Development mode** (`POSTERN_DEV`) relaxes several checks. Never run a reachable Hub with it.

## Mail content

- **HTML is sanitized on the Hub** with an allow-list sanitizer, and **rendered in a sandboxed
  iframe/WebView with scripts disabled** in every app. Two layers, so one bug isn't enough.
- **Remote images** load according to your setting (`block`, `known` senders only (the
  default), or `allow`), and always **through your Hub's image proxy**: signed URLs, size and
  type limits, no cookies, no referrer. Senders see your Hub's IP, not your device's.
- **SSRF guards:** the image proxy, one-click unsubscribe and autodiscovery refuse private,
  loopback and link-local addresses, so a malicious email can't make your Hub probe your
  home network.
- **Deletes go to Trash.** The Hub never mass-deletes mail at the provider because of a sync
  problem; the provider is always the source of truth.

## Push notifications and the relay

Apple and Google only accept pushes signed with the app developer's credentials, so phone
notifications go through a small **push relay**.

- **Show previews on mobile** (`notifyPreviewOnMobile`) is on by default: the push includes the
  sender, the subject and the first line. That text passes through the relay and Apple's or
  Google's push service.
- **Turn it off and pushes carry no mail content.** The relay then sees "device X has news",
  a thread ID and a badge count. The app fetches what it needs directly from your Hub.
- The relay stores only registration data: each Hub's ID, the name and version it sent, and a
  **hash** of its secret. It keeps no device list and no message history. Its logs never include payloads or full device tokens.
- Each Hub is rate-limited.
- Relay push is optional: leave `POSTERN_RELAY_URL` empty and phones rely on background refresh
  instead. (The Hub can also push to UnifiedPush endpoints; the Android app doesn't register
  one yet.)
- **Web Push** (browsers) is encrypted end-to-end to the browser and doesn't use the relay.

Details: [relay.md](relay.md).

## Apps

All apps hold only a revocable Hub session, **never provider credentials**.

**Desktop (Electron):**

- renderer processes run with `contextIsolation`, the Chromium `sandbox` and no Node.js
  integration; the only bridge to the system is a small, typed API
  (`window.mailclientDesktop`);
- only your Hub's origin loads inside the app. Every other link opens in your default browser,
  and only `http`, `https` and `mailto` links are passed on;
- permission requests (camera, microphone, location, ...) are denied, except notifications;
- the app's own pages (connect screen, offline page) use a strict Content Security Policy;
- automatic updates are only enabled for signed builds.

**Mobile:** sign-in happens in the system browser (ASWebAuthenticationSession / Custom Tabs),
so the app never sees your password. Optional biometric app lock.

**Web:** served by your Hub, so it always matches your Hub's version; the session cookie is
`HttpOnly`.

## Operator checklist

- [ ] Use **Tailscale** unless you need public access. If public, use **HTTPS**.
- [ ] Public Hub behind Cloudflare Tunnel? Put **Cloudflare Access** in front of it (service token for the apps, email policy for browsers; `POSTERN_ACCESS_CLIENT_ID`/`POSTERN_ACCESS_CLIENT_SECRET`). The Hub hands the token only to signed-in apps, and a block never signs a device out.
- [ ] Don't expose plain HTTP to the internet.
- [ ] Turn on **2FA** (passkey or TOTP) for every account, especially admins.
- [ ] Keep the **key file outside the data directory** and back it up separately.
- [ ] Back up the data directory regularly, off the machine. Test a restore once.
- [ ] Keep the Hub **up to date**. The admin panel tells you when a release is out.
- [ ] Never run with `POSTERN_DEV` on a reachable Hub. Only set `POSTERN_TRUST_PROXY` behind a proxy.
- [ ] Use full-disk encryption on machines that might be stolen (laptops, NAS in a shared space).
- [ ] Run `postern-hub doctor` after changes.

## Verifying releases

Every release publishes:

- `checksums.txt`: SHA-256 checksums of every archive and package;
- **cosign** signatures (keyless, issued to the project's GitHub release workflow) for the
  checksums file and the Docker images;
- an **SBOM** (software bill of materials) for each archive.

Check a download:

```sh
sha256sum --check --ignore-missing checksums.txt
```

Verify the Docker image signature:

```sh
cosign verify ghcr.io/theoriuhd/postern-hub:1 \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github.com/TheOriUHD/postern/\.github/workflows/release\.yml@refs/tags/v'
```

Verify the checksums file (download `checksums.txt.sig` and `checksums.txt.pem` from the same
release):

```sh
cosign verify-blob checksums.txt \
  --signature checksums.txt.sig --certificate checksums.txt.pem \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github.com/TheOriUHD/postern/'
```

A valid checksums file plus a matching `sha256sum` proves the archive came from the project's
release workflow.

Builds use `-trimpath` and are statically linked (`CGO_ENABLED=0`), so they are easy to
reproduce from the tagged source.
