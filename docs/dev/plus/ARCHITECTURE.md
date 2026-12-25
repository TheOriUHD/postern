# Postern+ architecture

Postern+ is hosted Postern: we run a Hub for each customer (or family), and they use the normal
Postern apps with it. Self-hosting doesn't change: the same `postern-hub` binary, the same apps.
The API is in [API.md](API.md), operations in [RUNBOOK.md](RUNBOOK.md).

```
             posternmail.app (website: "Postern+" link, reads the postern_plus=1 hint cookie)
                    │
browser ──► Caddy ──┼── plus.posternmail.app ──────► postern-plus (127.0.0.1:8790)
apps    ──►  :443   │                                 ├─ portal (apps/plus, static files)
                    │                                 ├─ accounts, 2FA, passkeys, sessions
                    │                                 ├─ plans, fake billing, invoices, webhooks
                    │                                 ├─ OIDC provider for the Hubs
                    │                                 ├─ central Google/Microsoft redirects
                    │                                 ├─ email (Cloudflare Email Sending / SMTP)
                    │                                 └─ provisioner (systemctl via polkit)
                    │                                          │ start/stop/restart/clean
                    └── <id>.hub.posternmail.app ──► postern-hub@<id>.service
                         (on-demand TLS, ask ▲)       unix:/run/postern-hubs/<id>/hub.sock
                                                      POSTERN_HOSTED=1, own dynamic user
```

## Pieces

| Piece | Code | Runs as |
|---|---|---|
| Service | `hub/cmd/plus`, `hub/internal/plus` | `postern-plus.service`, user `postern-plus` |
| Portal | `apps/plus` (React, Vite) | static files served by the service |
| Hubs | `hub/cmd/hub` with `POSTERN_HOSTED=1` | `postern-hub@<id>.service`, `DynamicUser` |
| Reverse proxy | `deploy/plus/Caddyfile` | `caddy.service` |

The service and the Hub live in the same Go module, so the service uses the Hub's own
packages for the shared contracts (`hostedauth`, `zakeys`, `platform` types).

## Data the service keeps

`/var/lib/postern-plus/plus.db` (SQLite, one connection, WAL) and `plus.key` (32-byte master
key, created on first start). The master key seals TOTP secrets, each Hub's shared secret and
the OIDC signing key; passwords are Argon2id hashes. Tables: accounts, sessions, flows
(sign-up, reset, MFA, email change), recovery codes, passkeys, hubs, subscriptions, invoices,
family invites, beta codes, exports, audit, notices (sent reminders), webhook events, and the
fake provider's own tables (`fake_*`), kept separate as if they were another company's.

The service never sees mail, mailbox passwords or encryption passwords. It relays wrapped keys
(see "Zero-access encryption") and stores only who has an account, their plan and invoices.

## Hubs

One Hub per owner account. The Hub id is 10 lowercase base32 characters (`[a-z2-7]{10}`); its
URL is `https://<id>.hub.posternmail.app`. Family members are users on the owner's Hub.

**Provisioning** (`provision.go`): choosing a plan creates the Hub row and a 30-day trial, then
in the background: write `/etc/postern-plus/hubs/<id>.env` (id, shared secret, URLs, socket,
folders), `systemctl restart postern-hub@<id>`, wait for `/hosted/v1/status`, push the plan, and
create the owner's Hub user (`POST /hosted/v1/users`). The portal polls `/api/session` until the
Hub is `running`. A failed step marks the Hub `failed`; the scheduler retries every 5 minutes.

**Why Unix sockets and not ports.** Each Hub listens on `/run/postern-hubs/<id>/hub.sock`
(`POSTERN_LISTEN=unix:…`). No port allocation to keep in sync, nothing reachable over TCP
except through Caddy, and file permissions decide who may connect: the socket folder belongs
to the Hub's user and the group `postern-sock` (Caddy and the service). Caddy maps the host
name to the socket with one rule (`{re.hub.1}`), so a new Hub needs no Caddy reload. The Hub
treats a socket peer as the local proxy and takes the client IP from `X-Forwarded-For`
(`httpx.ClientIP`).

**Isolation.** Every Hub runs as its own dynamic user (`DynamicUser=yes`,
`User=postern-hub-<id>`), so one Hub can't read another's files, environment or memory. Its
data (`StateDirectory=postern-hubs/<id>`) and key (`postern-hub-keys/<id>`) live under
`/var/lib/private/`, which only root can enter. It sees only its own socket folder, not
`/etc/postern-plus` or the service's data, not D-Bus, and has memory and task limits.
Hosted Hubs also refuse mailbox servers on loopback, private, CGNAT and link-local addresses
(`provider.DialControl`), so a customer can't point IMAP at the machine's own services.

**Start, stop, delete.** The service may only start, stop, restart and clean
`postern-hub@<id>.service` units (`50-postern-plus.rules`); it can't enable unit files. So Hub
units aren't enabled: at its own start (and at boot) the service starts every Hub that should
run. Deleting a Hub stops it and runs `systemctl clean --what=state --what=runtime`, which
removes its data and key folders, then removes its env file.

**Health.** Every 5 minutes the service asks each running Hub for `/hosted/v1/status`
(version, users, mailboxes, storage, whether the index is locked) and stores it for the
operator console; it re-pushes the plan when the Hub's copy is stale.

## Sign-in

- **Portal:** email + password (Argon2id), optional TOTP or passkey as second factor, or a
  passkey alone. Sessions are HttpOnly cookies; the non-secret `postern_plus=1` cookie on
  `.posternmail.app` tells the website to show "Account" instead of "Sign in".
- **Hubs:** the service is the Hubs' OIDC provider. Each Hub is a client (`client_id` = Hub id,
  secret derived from the shared secret). The Hub's normal OIDC sign-in is used with
  `POSTERN_HOSTED=1` turning off password sign-in, invites and setup on the Hub.
- **Apps:** the app opens `https://plus.posternmail.app/app/connect?…` in the system browser
  (PKCE, device key). The portal signs the user in if needed, asks "Open Postern on
  <device>?", and hands over to the Hub's OIDC start with `returnTo=/app-login?…`. The Hub
  signs the browser in (silently, the portal session exists), its app-login page confirms with
  the encryption password-derived key, and redirects to
  `postern://plus-callback?code=…&state=…&hub=<Hub URL>`. The app redeems the code at the Hub,
  so it learns which Hub to use from the callback. Nothing is typed into the app.

## Zero-access encryption

Every hosted Hub runs with encryption passwords on (`POSTERN_ZERO_ACCESS`) and the mail index
locked with them (`POSTERN_INDEX_LOCK`). The portal derives keys in the browser
(Argon2id → auth key + password key), creates the account key `K`, the recovery key and the
data key, and sends only wrapped values (`wrappedK`, `wrappedKRecovery`, `wrappedDek`, a key
check value and `recoveryAuth`) through the service to the Hub
(`POST /hosted/v1/users/{id}/encryption`). The service can't open any of them.

A restart or crash keeps the Hub unlocked: systemd holds the keys in memory for the new process
(`hub/internal/keykeep`, at most 15 minutes after an orderly shutdown). After a reboot or
`systemctl stop` the index is locked until a user unlocks it: an app signing in, or the
portal (`/api/encryption/unlock`), seals the data key to the running Hub's ephemeral P-256 key
(`/hosted/v1/unlock-key`, new on every start). Only that Hub process can open the box.

Exports: the Hub builds the export and encrypts it with a key derived from the data key
(`platform.ExportKey`, HKDF "postern-export-v1"); the service stores the ciphertext for 7 days;
the portal decrypts it in the browser after the user enters the encryption password.

## Plans and billing

Plans: **Postern+** (1 person, 15 mailboxes, 15 GB; €4/month, €40/year) and **Postern+ Family**
(up to 6 people, 40 mailboxes, 60 GB; €8/month, €80/year). 30-day trial without a card. During
the beta the `BETA` coupon (100 %) is applied to every checkout.

The `Billing` interface (`billing.go`) is what a real merchant of record (Paddle, Lemon
Squeezy, Stripe) would provide: customers, hosted checkout, plan changes, cancel/resume,
payment-method update, signed webhooks. `fakepay.go` implements it in-process with its own
tables, hosted checkout page (`/checkout/<id>` in the portal) and test cards, and delivers
webhooks through the real webhook handler (signature, timestamp, event-id dedupe), so the
service code that reacts to payments is the code that will run with a real provider.

Lifecycle (`scheduler.go`, every minute): trial reminders 7 and 1 days before the end; trial
end without a subscription → read-only; failed renewal → `past_due` with 7 days grace (retries
every 48 h) → read-only; read-only lasts 14 days (sign-in, read, export; no sync, no sending)
→ the Hub and its data are deleted; members keep accounts without a Hub. The Hub learns the
plan from `PUT /hosted/v1/plan` and enforces limits and read-only itself.

Invoices: numbered `PP-<year>-<6 digits>`, HTML and PDF (a hand-written one-page PDF), 19 %
VAT included; the fake provider's invoices say "Test invoice".

## Email

`mailer.go`: Cloudflare Email Sending (production), SMTP with STARTTLS, or the log mailer
(development; refused in production). Every message has a text and HTML part, English or
German by the account's language (`templates.go`). From `no-reply@` (account) or `billing@`
(billing), Reply-To `plus@`. Sending retries three times in the background.

## Hub in hosted mode

`POSTERN_HOSTED=1` (plus `POSTERN_HOSTED_ID`, `POSTERN_HOSTED_SECRET`, `POSTERN_PLUS_URL`,
`POSTERN_PLUS_INTERNAL_URL`, `POSTERN_OAUTH_REDIRECT_BASE`, `POSTERN_PUBLIC_URL`) turns a Hub
into a Postern+ Hub (`hub/internal/platform/hosted.go`):

- **Defaults:** encryption passwords on, index lock on, the official push relay, OIDC against
  `POSTERN_PLUS_URL` with the derived client secret; password sign-in, setup and invites off.
- **Managed in the portal:** Hub-wide admin settings, users, invites, sign-in methods and
  turning encryption off answer `403` with a pointer to the portal.
- **Plan:** limits (users, mailboxes, storage) answer `403 plan_limit`; `read_only` blocks
  every change except signing in, account and device management.
- **`GET /api/v1/info`** says `hosted: true` and `plusPortal`, and the capability `plus`.
- **For the apps** (Hub session): `GET /api/v1/plus` → plan, status, dates, role, usage,
  portal links; `POST /api/v1/plus/delete-account` → forwards an in-app account deletion
  (App Store rule 5.1.1(v)) to the service, which deletes the portal account too.
- **For the service** (`Authorization: Bearer <Hub secret>`, only over the socket; Caddy
  answers 404 for `/hosted/*`):

| Endpoint | Purpose |
|---|---|
| `GET /hosted/v1/status` | health, version, counts, storage, whether the index is locked |
| `PUT /hosted/v1/plan` | plan, status, dates, limits, owner |
| `POST /hosted/v1/users` | create a user `{email, name, subject}` (idempotent by subject) |
| `PATCH`/`DELETE /hosted/v1/users/{id}` | rename, change email, disable; delete with data |
| `POST /hosted/v1/users/{id}/revoke-sessions` | sign out every app and browser |
| `GET`/`POST /hosted/v1/users/{id}/encryption` | read / set the wrapped keys |
| `POST /hosted/v1/users/{id}/encryption/password` | change the encryption password |
| `GET /hosted/v1/unlock-key`, `POST /hosted/v1/users/{id}/unlock` | unlock after a restart |
| `POST /hosted/v1/users/{id}/export` | build an encrypted export |

- **Central OAuth redirects:** Google and Microsoft redirect to
  `<POSTERN_OAUTH_REDIRECT_BASE>/oauth/<provider>/callback`; the Hub's `state` carries its id
  and a MAC with its secret, and the service forwards the callback to the right Hub. One
  Google app and one Microsoft app serve every Hub.
- **Calls to the service:** usage reports every 15 minutes and in-app deletion, to
  `POSTERN_PLUS_INTERNAL_URL` (`http://127.0.0.1:8790` on the server).

## Local development

`.claude/launch.json` → `plus-dev` runs the whole stack: the service with the local
provisioner, which starts real Hub processes on `127.0.0.1:8800–8899`
(data in `data/plus-dev/hubs/<id>/`), the log mailer (codes appear in the service log), the
fake provider and the dev clock (`POST /api/ops/dev/clock`). The portal is served from
`apps/plus/dist`; for hot reload run `pnpm --filter @postern/plus dev` (port 5190, proxies to
the service). `scripts/plus-e2e.sh` drives the whole flow against a running stack, and
`go test ./internal/plus/` does the same with its own stack.
