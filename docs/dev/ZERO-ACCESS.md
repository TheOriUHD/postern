# Zero-access encryption

Status: phases 1–3 built (2026-12-19); not released yet.

## Goal

A user can turn on an **encryption password**. From then on the Hub stores that user's data
so that nobody with the server's disk, its backups or its master key can read it: not the
mailbox passwords and tokens, not stored messages and attachments, not (in phase 3) the
metadata. Only the user's devices hold the key. The Hub gets the key in memory, from one of
the user's devices, so the work that has to happen while all devices are off still happens:
inbox watching, push notifications with sender and subject, rules, send later.

It is opt-in per user and works on every Hub, self-hosted or hosted. Nothing changes for users
who don't turn it on.

## What it protects, honestly

| Against | Protected? |
|---|---|
| A copy of the disk, a backup, a stolen data folder, the master key file | Yes |
| The Hub's admin (another person on a shared Hub) reading the database | Yes for everything sealed with the user key (phase 1), metadata too after phase 3 |
| The push relay, Apple, Google | Yes after phase 2 (payloads encrypted per device) |
| Root on the running machine, with a memory dump | **No.** A Hub that works while your devices are off must hold your key in memory. Only confidential VMs with attestation remove this. |

## Keys

```
password ──Argon2id(salt)──▶ M ──HKDF "postern-auth-v1"──▶ authKey  (sent as the "password")
                                └─HKDF "postern-enc-v1"───▶ pwKey   (never leaves the device)

K  (account key, random)   stored: AES-GCM(pwKey, K)        aad "account-key:<user>"
                                   AES-GCM(recoveryKey, K)  aad "account-key-recovery:<user>"
DEK (user data key, exists today)  stored: AES-GCM(K, DEK)  aad "dek:<user>"   (wrap = 'account')
                                   kcv = HMAC-SHA256(DEK, "postern-kcv-v1")
```

- Argon2id parameters: t=3, m=64 MiB, p=1, 32-byte output; salt 16 random bytes per user. The
  parameters are stored with the user, so they can be raised later.
- **One password.** The client turns the password into `authKey` and sends that where it sent
  the password before (sign-in, confirming the password, changing it, deleting the account). The
  Hub hashes `authKey` with Argon2id as it hashes passwords today, so the sign-in code stays the
  same. The Hub never sees the password or `pwKey`. (Bitwarden's model. OPAQUE would also hide
  `authKey`; it adds little while the Hub holds the DEK in memory anyway.)
- `POST /api/v1/auth/prelogin {email}` returns `{kdf: "argon2id", salt, t, m, p}` for a
  zero-access user, else `{kdf: "none"}` (also for unknown addresses).
- The **recovery key** is 32 random bytes, shown once as a code to save or print. It unwraps `K`
  when the password is forgotten.
- Hub-wide secrets (OAuth client secret, VAPID key, relay secret) stay with the master key: they
  are the Hub's, not the user's.

## The Hub, locked and unlocked

- A user's DEK with `wrap = 'account'` can't be unwrapped by the Hub. At start every such user is
  **locked**: `vault.dek` returns `vault.ErrLocked`.
- `POST /api/v1/account/unlock {key}`: a signed-in device sends the DEK (it unwrapped it with `K`).
  The Hub checks it against `kcv` and keeps it in memory only. Then the user's sync, push and
  rules start.
- While locked, the user's API calls that need their data answer `423` with code `locked`; the
  apps unlock (silently if they hold `K`, else they ask for the password). Background work for
  that user waits instead of failing: no error spam, no "mailbox failed" states.
- `GET /api/v1/account/encryption` returns the user's wrapped values (`salt`, parameters, the
  wrapped `K`, the wrapped DEK), so a device that holds `K` or the password can unlock.

## Turning it on, changing it, losing it

- **On:** `POST /api/v1/account/encryption/key {password}` hands the device the DEK after
  checking the password; the device picks a salt, makes `K` and the recovery key, wraps
  everything, checks its own wraps by unwrapping them, and sends `POST
  /api/v1/account/encryption {authKey, salt, params, wrappedK, wrappedKRecovery, wrappedDEK}`.
  The Hub swaps the password hash and the DEK wrap in one transaction.
  The key it hands out is a **fresh DEK**: when the device sends it back wrapped, the Hub
  switches to it and keeps the old one (and any older ones) sealed with the new one, in
  `user_keys.previous_keys`, so data written before still opens. Backups made before hold only
  the old, Hub-wrapped DEK, so they can't open anything written afterwards.
- **Change the password:** the device unwraps `K` with the old `pwKey`, wraps it with the new
  one, sends the new `authKey` and wrapped `K`. Nothing else is re-encrypted.
- **Forgot the password:** `POST /api/v1/auth/recover/begin {email, recoveryAuth}` returns a
  one-time token (10 minutes), the user id and the recovery-wrapped `K`; the device unwraps `K`
  with the recovery key, wraps it for the new password and sends `POST
  /api/v1/auth/recover/finish`. Every device is signed out; the user signs in with the new
  password. Without the recovery key: **start over** (an admin resets the password with
  "start over": `POST /api/v1/admin/users/{id}/reset-password {startOver: true}` or `hub admin
  reset-password --start-over`) gives the user a new DEK and turns the encryption password off.
  Everything sealed with the old DEK can't be read any more: mailbox sign-ins are cleared (the
  apps ask to sign in again), stored message bodies are fetched again. The mail itself stays at
  the provider.
- **An admin password reset** on a zero-access user sets a sign-in password but can't unlock the
  data: it answers `409 start_over_needed`, and the admin panel says the user needs the recovery
  key, or to start over.
- **Off:** the device sends the DEK and the new sign-in password (`DELETE
  /api/v1/account/encryption`); the Hub checks the DEK, wraps it with the master key again and
  stores the new password's hash. Other devices are signed out.

## Devices

- Desktop and phone apps keep `K` in the Keychain / Credential Manager / Keystore after signing
  in, and unlock the Hub by themselves whenever it is locked (`locked` on the WebSocket hello or
  a `423`).
- **Pairing** passes `K` from the approving device to the new one inside the pairing exchange,
  end to end (P-256 between the two devices); the Hub relays only ciphertext.
- Passkey and single sign-on sign-in don't yield `K`: the app asks for the password once (passkey
  PRF can replace that later).
- The web app keeps `K` in memory for the tab; after a Hub restart it unlocks if the tab is open,
  else it asks for the password at the next visit.

## Device keys, sealed pushes and pairing (phase 2)

**Device key.** Every app makes a P-256 key pair once (Secure Enclave / Keystore where it can,
else the platform's secure storage) and registers the public half: `PUT
/api/v1/devices/current/key {publicKey}` (65-byte uncompressed point, base64). P-256 rather
than X25519 because CryptoKit, Android, .NET and WebCrypto all have it built in.

**Sealed box** (`zakeys.SealTo`, `sealTo` in `packages/core`): `0x01 | ephemeral public key (65)
| nonce (12) | AES-256-GCM ciphertext and tag`, key = HKDF-SHA256(ECDH, salt = ephemeral ‖
recipient public key, info = purpose). Purposes: `postern-push-v1`, `postern-pairing-v1`.

**Push.** For a device with a key, the push the Hub hands to the relay carries no readable
content: the title is "New mail" and `sealed` holds `{title, subtitle, body, senderEmail,
messageIdHeader}` sealed to the device. The iOS notification service extension (and the Android
and Mac handlers) open it and show the real preview. The relay and Apple/Google see only
ciphertext. This applies to every user with previews on, not only zero-access accounts, and a
relay that predates `sealed` still delivers the generic "New mail". Devices without a key get
the old payload until they update.

**Locked wake-up.** When a Hub starts with zero-access users locked, it sends each of their
relay devices a background `wake` push with `reason: "unlock"` (at start, after 5 and 30
minutes, then every 6 hours while still locked). An app that holds `K` unlocks without the
user; otherwise it posts a local "Open Postern to unlock your mail" notification.

**Pairing.** The new device sends its public key with the claim (`POST /api/v1/pairing/claim
{…, publicKey}`). The approving device, if it holds `K`, seals `K` to that key and sends it with
the approval (`sealedAccountKey`); the new device gets it back from the poll with its session
and stores it. The Hub relays only the box. Limit: a Hub that is itself malicious could swap the
public key in the claim; zero-access protects data at rest and from an operator reading disks
and backups, not from a Hub that is running hostile code (see the threat table above).

**App sign-in.** Native apps sign in through the Hub's browser page (PKCE) and never see the
password. The app adds its public key to the page's URL (`device_key`, base64url); the page,
which has the password or `K`, seals `K` to it and sends it with the code (`POST
/api/v1/auth/app-code {…, publicKey, sealedAccountKey}`). The app gets the box back from
`app-token` (`AuthResult.sealedAccountKey`), opens it with purpose `postern-pairing-v1` and keeps
`K` in its secure storage.

**The engine unlocks.** Every native app runs the mail engine (`hub/internal/clientmode`), so the
unlock lives there once. The app gives the engine `K` (gomobile `Start` config `accountKey`,
`engine.SetAccountKey`, `POSTERN_ACCOUNT_KEY` for the `hub engine` subprocess, or `PUT
/api/v1/engine/account-key`). When the Hub says the user is locked (the `hello` flag or a 423),
the engine fetches `wrappedDek`, opens it with `K` and posts the data key to `/account/unlock`.
Without `K` it reports `locked` (Status, its own `hello`, and an `account.locked` event); the app
asks for the password and posts it to `POST /api/v1/engine/unlock`, which derives the keys on the
device, unlocks the Hub and returns `K` to keep. On password-checked routes (re-authentication,
pairing approval, turning the feature on or off) the engine replaces a typed password with the
derived sign-in key, so apps send what the user typed and the Hub never sees it. Devices refuse
Argon2 parameters outside fixed limits (`zakeys.CheckParams`), so a Hub can't make a phone
spend a gigabyte on a derivation.

## Metadata at rest (phase 3)

Bodies, attachments and sign-ins are sealed per user since phase 1, but the mail index
(subjects, addresses, snippets, the search index, threads, drafts, contacts, rules, settings,
the change feed) lived in plain SQLite columns. Phase 3 moves it into its own encrypted file.

- **Two files.** `hub.db` keeps only what the Hub needs while nobody has unlocked: users,
  sessions, devices, push registrations, passkeys, pairing, invites, security events, the key
  tables (`user_keys`, `user_encryption`, `index_keys`) and Hub settings (`kv`). `mail.db`
  holds everything else. The Hub opens `hub.db` and attaches `mail.db` to every connection
  (`ATTACH … AS mail`), so the SQL needs no changes: SQLite finds unqualified tables in either.
- **Encrypted with Adiantum.** The SQLite driver is `github.com/ncruces/go-sqlite3` (pure Go,
  translated from Wasm, no JIT, so it runs on iOS too) with its `adiantum` VFS: every 4 KiB page
  of `mail.db` (and its WAL) is encrypted with the **index key** `S`, 32 random bytes per Hub.
  Adiantum is deterministic disk encryption: someone with several copies of the file learns
  which pages changed, nothing more. Temp files stay in memory.
- **Who holds `S`.** `index_keys` in `hub.db` stores it wrapped:
  - `holder = 'hub'`: AES-GCM(master key, S), aad `index-key:hub`.
  - `holder = <user id>`: AES-GCM(that user's DEK, S), aad `index-key:<user>`.
- **Default (self-hosted):** only the `hub` wrap. `mail.db` opens at start, as before; a copy of
  the data folder or a backup is unreadable without the master key file.
- **`POSTERN_INDEX_LOCK=1` (hosted):** every user with an encryption password gets a wrap when
  they unlock, and once one exists the `hub` wrap is deleted. After a reboot or a stop `mail.db`
  stays closed until one of those users unlocks (a restart under systemd hands the keys over in
  memory, `hub/internal/keykeep`); their DEK unwraps `S`. The operator's disk, backups
  and master key show account names and devices, nothing about mail. Meant for Hubs that belong
  to one customer or household: on a Hub shared by strangers, everyone's mail would wait for the
  first of them to unlock.
- **While `mail.db` is closed** the Hub answers sign-in, devices, pairing and the account
  encryption endpoints (unlock among them) as usual; every other API call answers `423 locked`,
  so the apps unlock as they do for a locked user, and the WebSocket hello says `locked`.
  Background mail work and backups wait. Unlocking opens `mail.db` on every connection.
- **Keeping wraps right:** unlocking adds or refreshes the user's wrap (their DEK may have been
  rotated); turning the encryption password off, starting over and deleting the user remove it.
  When the last user wrap goes, the `hub` wrap comes back (the Hub has `S` in memory then). If
  `S` is lost (the last holder started over while `mail.db` was closed), the index starts empty:
  mail is synced again from the providers; drafts, rules, contacts and settings kept only on the
  Hub are gone, as with any lost key.
- **The device engine** (phone and desktop apps without a Hub of their own nearby) uses the same
  two files; its `mail.db` is not encrypted by the Hub, the device's own storage encryption
  covers it. An app may ask for it to be encrypted anyway (`POSTERN_CACHE_KEY`, a key the app
  keeps in the device's secure storage; Windows: DPAPI). Turning that on or off rewrites
  `mail.db` once at the next engine start (`POSTERN_CACHE_KEY_PREVIOUS` names the key it may
  still be under); one that opens with no key given starts empty and is fetched again.
- **Upgrading** a Hub from before phase 3 moves the tables from `hub.db` into a new `mail.db`
  once, then vacuums `hub.db` so no plaintext pages stay behind. The pre-migration backup
  (`pre-migrate-*.db`) is plaintext, as all backups were before: delete it once the Hub runs.

## Phases

1. **Hub core and web app.** KDF and wraps, prelogin, enable/change/disable/recovery,
   locked state with `ErrLocked` handled in sync, sending, rules and the API (`423` wins over
   any provider error that wraps it), `locked` on the WebSocket hello, unlock endpoint, web app
   flows. Go and TypeScript share test vectors (`hub/internal/zakeys`,
   `packages/core/test/zeroaccess.test.ts`). A fresh DEK on turning it on, and start over
   without a recovery key. Done.
2. **Apps and push.** Mac, iOS, Windows, Linux, Android: KDF (from the Go engine), `K` in secure
   storage, auto-unlock, pairing transfer. Each device registers a P-256 public key; push
   payloads are sealed to it and opened in the notification extension. A locked Hub asks the
   relay for a silent push so a device wakes and unlocks it. Done; the option is on for every
   Hub (`POSTERN_ZERO_ACCESS=0` hides it).
3. **Metadata at rest.** `mail.db`, encrypted with the index key; locked with the users'
   encryption passwords on hosted Hubs (`POSTERN_INDEX_LOCK=1`). See above.