# Zero-access encryption

Status: design, phase 1 in progress (2026-12-18).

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
  Backups made before still hold the old, Hub-wrapped DEK: the app says so and offers to delete
  them (re-encrypting under a fresh DEK is a later step).
- **Change the password:** the device unwraps `K` with the old `pwKey`, wraps it with the new
  one, sends the new `authKey` and wrapped `K`. Nothing else is re-encrypted.
- **Forgot the password:** `POST /api/v1/auth/recover/begin {email, recoveryAuth}` returns a
  one-time token (10 minutes), the user id and the recovery-wrapped `K`; the device unwraps `K`
  with the recovery key, wraps it for the new password and sends `POST
  /api/v1/auth/recover/finish`. Every device is signed out; the user signs in with the new
  password. Without the recovery key: **start over** deletes everything sealed with the old DEK (mailbox sign-ins,
  stored messages) and makes a new DEK. The mail itself stays at the provider; the user adds
  the mailboxes again.
- **An admin password reset** on a zero-access user sets a sign-in password but can't unlock the
  data: the user needs the recovery key or starts over. The admin panel says so.
- **Off:** the device sends the DEK and the new sign-in password (`DELETE
  /api/v1/account/encryption`); the Hub checks the DEK, wraps it with the master key again and
  stores the new password's hash. Other devices are signed out.

## Devices

- Desktop and phone apps keep `K` in the Keychain / Credential Manager / Keystore after signing
  in, and unlock the Hub by themselves whenever it is locked (`locked` on the WebSocket hello or
  a `423`).
- **Pairing** passes `K` from the approving device to the new one inside the pairing exchange,
  end to end (X25519 between the two devices); the Hub relays only ciphertext.
- Passkey and single sign-on sign-in don't yield `K`: the app asks for the password once (passkey
  PRF can replace that later).
- The web app keeps `K` in memory for the tab; after a Hub restart it unlocks if the tab is open,
  else it asks for the password at the next visit.

## Phases

1. **Hub core and web app.** KDF and wraps, prelogin, enable/change/disable/recovery,
   locked state with `ErrLocked` handled in sync, sending, rules and the API (`423` wins over
   any provider error that wraps it), `locked` on the WebSocket hello, unlock endpoint, web app
   flows. Go and TypeScript share test vectors (`hub/internal/zakeys`,
   `packages/core/test/zeroaccess.test.ts`). Turning it on is behind `POSTERN_ZERO_ACCESS=1`
   until the apps can unlock. Not built yet: start over without a recovery key, and a fresh
   DEK on turning it on (old backups keep the Hub-wrapped DEK).
2. **Apps and push.** Mac, iOS, Windows, Linux, Android: KDF (from the Go engine), `K` in secure
   storage, auto-unlock, pairing transfer. Each device registers an X25519 public key; push
   payloads are sealed to it and opened in the notification extension. A locked Hub asks the
   relay for a silent push so a device wakes and unlocks it. Then the flag goes away.
3. **Metadata at rest.** Subjects, addresses, snippets, the search index, drafts, contacts,
   rules and settings sit in `hub.db` as plain columns today. Options: an encrypting SQLite VFS
   (needs a driver that supports one, e.g. ncruces/go-sqlite3 with Adiantum, also inside the
   phone engine), or, for one-customer hosted Hubs, the data folder on an encrypted file system
   unlocked with a key derived from the DEK. Decide after phase 2.
