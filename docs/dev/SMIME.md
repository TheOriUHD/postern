# S/MIME signing

A person adds a `.p12` / `.pfx` file and its password once, on any device. Every message from
that address is then signed, whichever device or the web sends it. No other setup.

## How it works

- The Hub opens the file, keeps the key and chain sealed with the user's key (`smime_certs`),
  and never keeps the password.
- Files written by Java software (Actalis, for one) are BER, which the PKCS#12 library doesn't
  read; `smimesign/ber.go` rewrites them to DER after checking the file's checksum.
- A desktop or phone engine sends mail itself, so it caches a sealed copy
  (`GET /vault/smime`, the same trust rule as mailbox sign-ins): shortly after start, every
  10 minutes, and before signing. It can sign while the Hub is away.
- Signing happens where the MIME message is built (`compose/sendmsg.go`), so web, scheduled,
  and device sends share one implementation (`compose/smimesign`).
- Reactions, read receipts, automatic replies and rule mail are not signed. No encryption.

## API

| Route | Body → answer |
|-------|---------------|
| `GET /api/v1/smime` | → `{certificates: [SmimeCertificate]}` |
| `POST /api/v1/smime` | `{data: <file, base64>, password}` → `{certificate}`; 400 with a message to show as is |
| `PATCH /api/v1/smime/{id}` | `{signByDefault}` → `{certificate}` |
| `DELETE /api/v1/smime/{id}` | → `{}` |

`SmimeCertificate`: `id, emails[], name, issuer, notBefore, notAfter, expired, signByDefault, fingerprint`.

Drafts carry `sign?: boolean`. Omitted: the certificate of the From address decides
(`signByDefault`, and not expired). `true` without a usable certificate fails the send; mail is
never sent unsigned when signing was asked for.

## App screens

- **Settings → Signing certificates** ("Digital signatures"): add file + password, list
  (address, name, issuer, valid until), "Sign my messages" switch, remove (with confirmation).
  Warn from 30 days before expiry and when expired. Empty state says what it does in one
  sentence and needs no knowledge of S/MIME.
- **Compose:** only when the From address has a certificate, a small "Signed" toggle, on by
  default. Sends `sign` only when the person changed it.
- A new certificate for an address replaces the old one.
