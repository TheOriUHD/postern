# Postern+ service API

The Postern+ service (`hub/cmd/plus`, `hub/internal/plus`) serves the portal (the single-page
app in `apps/plus`), the portal's JSON API, the OIDC provider for hosted Hubs, the fake payment
provider and the endpoints Caddy and the Hubs call. Architecture: [ARCHITECTURE.md](ARCHITECTURE.md).
Operating it: [RUNBOOK.md](RUNBOOK.md).

Hosts: `https://plus.posternmail.app` in production (`POSTERN_PLUS_URL`), `http://localhost:8790`
in development. Customer Hubs: `https://<hubid>.hub.posternmail.app` (`<hubid>`: 10 lowercase
base32 characters, `[a-z2-7]{10}`).

## Conventions

- JSON in and out, UTF-8. Times are RFC 3339 strings in UTC. Money is in cents (`amount: 400`
  = €4.00), currency `EUR`.
- Errors use the Hub's format: `{"error": {"code": "…", "message": "…", "details": …}}` with the
  HTTP status. `message` is English and can be shown as is; the portal translates known `code`s
  (see the table at the end) and falls back to `message`.
- **Session:** an HttpOnly cookie `plus_session` (Secure in production, SameSite=Lax, Path=/).
  While signed in, the service also sets the non-secret hint cookie `postern_plus=1`
  (Domain=.posternmail.app in production, no Domain in development, Path=/, 30 days, not
  HttpOnly, SameSite=Lax) and deletes it on sign-out. The portal does not need to touch it, but
  `signOut()` in the portal also clears it client-side as a fallback.
- **CSRF:** every request with a method other than GET/HEAD to `/api/` must carry the header
  `X-Postern-Plus: 1`; requests with an `Origin` header must be same-origin. Otherwise `403 csrf`.
- **Step-up:** endpoints marked *step-up* need `password` in the body (the account password), or
  a sign-in on this session within the last 10 minutes. Wrong password: `403 reauth_required`
  with `details.password = true`. Accounts with 2FA may pass `totp` instead of `password`.
- **Rate limits:** `429 rate_limited` with a `Retry-After` header (seconds) and
  `details.retryAfter` (seconds).
- Language: `lang` is `en` or `de`. The portal sends `Accept-Language`; the account stores the
  language the user picked (used for emails).

## Configuration for the portal

`GET /api/config` (public)

```json
{
  "env": "development|staging|production",
  "beta": true,                    // sign-up needs a beta code
  "turnstileSiteKey": "0x4AAA…",   // present when Turnstile is on: render the widget on sign-up
  "passkeys": true,                // WebAuthn usable on this host
  "plans": [Plan, …],
  "trialDays": 30,
  "webAppHint": "Your Hub's web app",
  "downloads": {"ios": "https://…", "mac": "https://…", "windows": "https://…", "android": "https://…", "linux": "https://…"},
  "siteUrl": "https://posternmail.app",
  "legal": {"imprint": "https://…", "privacy": "https://…", "terms": "https://…"},
  "fakeBilling": true              // the test payment provider is active (show the test card hint)
}
```

`Plan`:

```json
{"id": "plus", "name": "Postern+", "people": 1, "mailboxes": 15, "storageGb": 15,
 "prices": {"month": 400, "year": 4000}, "currency": "EUR"}
{"id": "family", "name": "Postern+ Family", "people": 6, "mailboxes": 40, "storageGb": 60,
 "prices": {"month": 800, "year": 8000}, "currency": "EUR"}
```

## Session

`GET /api/session` → `200 Session` or `401 unauthorized`.

```json
{
  "account": {
    "id": "acc_…", "email": "a@example.com", "name": "Alex", "lang": "en",
    "createdAt": "…", "operator": false,
    "totpEnabled": false, "passkeyCount": 0, "recoveryCodesLeft": 0,
    "pendingEmail": null
  },
  "hub": null | {
    "id": "k3x7qmb2pa", "url": "https://k3x7qmb2pa.hub.posternmail.app",
    "status": "provisioning|running|stopped|deleting|failed",
    "role": "owner|member",
    "encryptionSet": true,        // this account's encryption password exists on the Hub
    "hubUserId": "usr_…"         // the account's user id on the Hub (needed for key wrapping)
  },
  "subscription": null | Subscription,   // the plan this account uses (the owner's for members)
  "needs": ["encryption", "plan"],        // what the portal should ask for next, in order
  "recommend2fa": true                     // show the 2FA banner
}
```

`needs` values: `encryption` (the Hub exists but this account has no encryption password yet:
send the user to the encryption step), `plan` (no Hub and no family membership: pick a plan),
`hub` (the Hub is being created; poll `GET /api/session` every 2 s).

## Sign-up

1. `POST /api/signup/start` `{email, lang, betaCode?, inviteToken?, turnstileToken?}` →
   `200 {"signupId": "…", "expiresAt": "…"}`. Sends a 6-digit code to the address. Always
   answers the same for an address that already has an account (that address gets a "you
   already have an account" email instead). Beta: `betaCode` is required unless `inviteToken`
   (a family invite) is given; wrong code `403 beta_code_invalid`. Codes expire after 15
   minutes; at most 5 wrong tries.
2. `POST /api/signup/verify` `{signupId, code}` → `200 {"signupToken": "…"}`.
   Wrong code: `400 code_invalid` (`details.attemptsLeft`); expired: `410 gone`.
3. `POST /api/signup/complete` `{signupToken, name, password}` → `200 Session` and the session
   cookie. Password: 10–1024 characters, not one of the most common passwords (`400
   password_weak`). For a family invite (`inviteToken` given at step 1) the account joins the
   inviter's Hub; otherwise `needs` contains `plan`.
4. `POST /api/signup/resend` `{signupId}` → `200 {}` (rate limited: once a minute).

Choosing a plan (no card; starts the 30-day trial and creates the Hub):

`POST /api/hub` `{plan: "plus"|"family", period: "month"|"year"}` → `202 Session`
(`hub.status = "provisioning"`, `needs` = `["hub", "encryption"]`). Poll `GET /api/session` until
`hub.status` is `running`.

Setting the encryption password at sign-up (Argon2 in the browser, exactly like the web app's
`ZeroAccess.enable`, but the browser makes the data key itself because the Hub user is new):

```
kdf   = newKdf()                                 // @postern/core
keys  = deriveKeys(encryptionPassword, kdf)
K     = randomBytes(32); rec = randomBytes(32); dek = randomBytes(32)
wrappedK         = seal(keys.pwKey, K,  aadAccountKey(hubUserId))
wrappedKRecovery = seal(rec,        K,  aadAccountKeyRecovery(hubUserId))
wrappedDek       = seal(K,          dek, aadDataKey(hubUserId))
→ verify by opening all three again
```

`POST /api/encryption/setup`
`{authKey, kdf, wrappedK, wrappedKRecovery, recoveryAuth: recoveryAuth(rec), wrappedDek, kcv: b64(kcv(dek))}`
→ `200 {"encryptionSet": true}`; `409 conflict` if already set. Show `formatRecoveryKey(rec)`
once and require "I saved it" (download as a text file / copy / print) before continuing.
Then unlock the Hub right away so mail can sync (see *Unlock* below) with `dek`.

## Sign-in

`POST /api/signin` `{email, password}` →
- `200 Session` (no 2FA), or
- `200 {"mfa": {"token": "…", "methods": ["totp", "recovery", "passkey"]}}` (2FA on), then
  `POST /api/signin/mfa` `{token, totp?: "123456", recoveryCode?: "xxxx-xxxx"}` → `200 Session`.
- Wrong: `401 unauthorized` "Incorrect email or password". Disabled/suspended: `403 forbidden`.

Passkey sign-in (also usable instead of the password; counts as two factors):
`POST /api/signin/passkey/begin` `{}` → `200 {"token": "…", "options": PublicKeyCredentialRequestOptionsJSON}`;
`POST /api/signin/passkey/finish` `{token, credential: <PublicKeyCredential JSON>}` → `200 Session`.
After a password, a passkey can be the second factor: `POST /api/signin/mfa/passkey/begin`
`{token}` → options, `POST /api/signin/mfa/passkey/finish` `{token, credential}` → `200 Session`.

`POST /api/signout` → `204`. Clears both cookies.

Forgot password (the encryption password is not touched; mail stays encrypted):
`POST /api/password/forgot` `{email}` → `200 {"resetId": "…"}` (always), code by email.
`POST /api/password/reset` `{resetId, code, password}` → `200 {}`; every session is signed out;
2FA stays on.

## Account and security

- `GET /api/account` → `Session.account` plus `{"securityEvents": AuditEntry[] (last 20)}`.
- `PATCH /api/account` `{name?, lang?}` → `200 Session.account`.
- `POST /api/account/password` *step-up* `{password, newPassword}` → `200 {}`; other sessions
  are signed out.
- `POST /api/account/email` *step-up* `{password, email}` → `200 {"pendingEmail": "…"}`, code to
  the new address; `POST /api/account/email/confirm` `{code}` → `200 Session.account`. The Hub
  account's email changes too.
- TOTP: `POST /api/account/totp/setup` → `200 {"secret": "BASE32", "uri": "otpauth://…"}` (the
  portal draws the QR code from `uri`);
  `POST /api/account/totp/enable` `{code}` → `200 {"recoveryCodes": ["xxxx-xxxx", … 10]}`;
  `POST /api/account/totp/disable` *step-up* `{password, code}` → `200 {}`.
- `POST /api/account/recovery-codes` *step-up* `{password}` → `200 {"recoveryCodes": […]}`
  (replaces the old ones).
- Passkeys: `GET /api/account/passkeys` → `[{id, name, createdAt, lastUsedAt}]`;
  `POST /api/account/passkeys/register/begin` → `200 {"token", "options": PublicKeyCredentialCreationOptionsJSON}`;
  `POST /api/account/passkeys/register/finish` `{token, name, credential}` → `200 Passkey`;
  `PATCH /api/account/passkeys/{id}` `{name}`; `DELETE /api/account/passkeys/{id}` → `204`.
- Sessions: `GET /api/account/sessions` →
  `[{id, current, device, ip, createdAt, lastSeenAt}]`;
  `DELETE /api/account/sessions/{id}` → `204`;
  `POST /api/account/signout-everywhere` *step-up* `{password, includeApps: true}` → `200 {}`:
  every other portal session, and with `includeApps` every session on the Hub (apps and web app
  sign in again through the browser).
- `GET /api/account/audit` → `AuditEntry[]` (100 newest): `{at, action, detail, ip, actor}`.
  Actions: `signup`, `signin`, `signin_failed`, `signout`, `password_changed`,
  `password_reset`, `email_changed`, `totp_enabled`, `totp_disabled`, `recovery_codes`,
  `passkey_added`, `passkey_removed`, `sessions_revoked`, `plan_changed`, `subscription_canceled`,
  `subscription_resumed`, `payment_method_updated`, `family_invited`, `family_joined`,
  `family_left`, `family_removed`, `export_requested`, `deletion_requested`,
  `encryption_set`, `encryption_password_changed`, `encryption_recovered`, `suspended`,
  `resumed`.

## Encryption (zero-access; the service only relays wrapped values)

- `GET /api/encryption` → `200 {"set": true, "locked": false, "hubUserId": "usr_…", "kdf": {...},
  "wrappedK": "…", "wrappedKRecovery": "…", "wrappedDek": "…"}` (the Hub's
  `AccountEncryption` for this account's Hub user). `503 hub_unavailable` while the Hub is down.
- `POST /api/encryption/setup` — see sign-up.
- Change the encryption password (browser: derive old keys, open `K`, wrap it with the new
  `pwKey`): `POST /api/encryption/password`
  `{currentAuthKey, authKey, kdf, wrappedK}` → `200 {}`. Wrong current: `403 reauth_required`.
  Every app is signed out of the Hub (they sign in again through the browser).
- Forgot the encryption password, with the recovery key:
  `POST /api/encryption/recover/begin` `{recoveryAuth}` → `200 {"token", "userId", "wrappedKRecovery"}`;
  the browser opens `K` with the recovery key, wraps it for the new password;
  `POST /api/encryption/recover/finish` `{token, authKey, kdf, wrappedK}` → `200 {}`.
- **Unlock** (the Hub restarted and nobody unlocked it yet, or right after setup):
  `GET /api/encryption/unlock-key` → `200 {"publicKey": "<base64 65-byte P-256 point>"}` (the
  running Hub's key, new on every Hub start);
  `POST /api/encryption/unlock` `{sealedKey: b64(sealTo(publicKey, dek, "postern-hosted-unlock-v1"))}`
  → `200 {"locked": false}`. The service relays the box; only the Hub process can open it.

## Plan and billing

`Subscription`:

```json
{
  "id": "sub_…", "plan": "plus|family", "period": "month|year",
  "status": "trial|active|past_due|canceled|read_only|deleted",
  "trialEndsAt": "…"|null, "periodEndsAt": "…"|null,
  "cancelAtPeriodEnd": false,
  "graceEndsAt": "…"|null,        // past_due: read-only after this
  "readOnlyEndsAt": "…"|null,     // read_only: the Hub and its data are deleted after this
  "paymentMethod": null | {"brand": "visa", "last4": "4242", "expMonth": 12, "expYear": 2030},
  "coupon": null | {"code": "BETA", "percentOff": 100},
  "nextCharge": null | {"at": "…", "amount": 0, "currency": "EUR"},
  "members": 1, "seats": 1,
  "usage": {"mailboxes": 3, "storageBytes": 123456789}
}
```

Status meanings: `trial` (30 days, no card); `active` (paid or 100% off); `past_due` (a renewal
failed: 7 days grace, the Hub keeps working); `canceled` (ends at `periodEndsAt`, still works
until then; `cancelAtPeriodEnd = true`); `read_only` (14 days: sign-in, read, export; no sync,
no sending); `deleted`.

- `GET /api/subscription` → `Subscription` (members: their owner's, read-only fields only);
  `404 not_found` before the account has picked a plan.
- `POST /api/subscription/checkout` `{plan, period}` (owner) → `200 {"url": "/checkout/chk_…",
  "firstChargeAt": "…"|null}`. Used to subscribe (from trial, `read_only` or after cancelling).
  The portal navigates there. During a trial the card is saved now and first charged when the
  trial ends (`firstChargeAt`); the subscription is `active` from the moment of checkout.
- `POST /api/subscription/change` `{plan, period}` (owner, subscribed) → `200 Subscription`.
  The new plan's limits apply at once; the new price applies from the next renewal (no
  proration).
  Family → Plus with more than one person on the Hub: `409 too_many_members`.
- `POST /api/subscription/cancel` (owner) *step-up* `{password}` → `200 Subscription`
  (`cancelAtPeriodEnd = true`). In a trial: ends the trial now → `read_only`.
- `POST /api/subscription/resume` (owner) → `200 Subscription`.
- `POST /api/billing/payment-method` (owner) → `200 {"url": "/checkout/chk_…"}` (update page).
- `GET /api/billing/invoices` → `[Invoice]`:
  `{id, number, issuedAt, periodStart, periodEnd, description, subtotal, discount, total, tax,
  currency, status: "paid|open|failed|refunded", htmlUrl, pdfUrl}`.
- `GET /api/billing/invoices/{id}.html` → print-ready HTML; `GET /api/billing/invoices/{id}.pdf`
  → PDF (`Content-Disposition: attachment`).

### Checkout (fake provider; a real merchant of record hosts this page itself)

Route `/checkout/<id>` in the portal renders these (public, the id is the secret):

- `GET /api/checkout/{id}` → `{id, mode: "subscribe"|"update", email, plan, period, planName,
  subtotal, discount, total, currency, couponCode, status: "open"|"complete"|"expired",
  returnUrl, testCards: [{number, label}]}` (`testCards` only with the fake provider).
- `POST /api/checkout/{id}/pay` `{cardNumber, expMonth, expYear, cvc, name}` → `200 {"status":
  "succeeded", "returnUrl": "/billing?checkout=success"}` or `402 {"error": {"code":
  "card_declined"|"insufficient_funds"|"card_invalid", "message": …}}`. A `total` of 0 still asks
  for a card in `update` mode; in `subscribe` mode with total 0 the card is optional (send
  `{}`), because during the beta nothing is charged.
- Test cards: `4242 4242 4242 4242` succeeds; `4000 0000 0000 0002` is declined;
  `4000 0000 0000 9995` fails with insufficient funds; `4000 0000 0000 0341` is accepted but
  every later renewal fails (tests `past_due`). Any future expiry date and any 3-digit CVC.

Webhooks (provider → service): `POST /webhooks/billing`, header
`Postern-Signature: t=<unix>,v1=<hex HMAC-SHA256(secret, "<t>.<body>")>`; events
`subscription.created`, `subscription.updated`, `subscription.past_due`,
`subscription.canceled`, `payment_method.updated`, `invoice.paid`, `invoice.payment_failed`,
`refund.created`. Older than 5 minutes or a bad signature: `400`. Each event id is processed
once.

## Family (owner of a Family plan)

- `GET /api/family` → `{"seats": 6, "members": [{accountId, name, email, role, joinedAt}],
  "invites": [{id, email, createdAt, expiresAt}]}`.
- `POST /api/family/invites` `{email}` → `201 Invite` (sends the invite email; 7 days; seats
  counted with open invites: `409 no_seats_left`).
- `DELETE /api/family/invites/{id}` → `204`.
- `DELETE /api/family/members/{accountId}` *step-up* `{password}` → `204` (their Hub user and
  data are deleted; they keep a Postern+ account without a Hub).
- `POST /api/family/leave` (member) *step-up* `{password}` → `204`.
- Invite links: `/family/join?token=…` in the portal.
  `GET /api/family/invite?token=…` (public) → `{ownerName, email, valid, accountExists}`;
  `POST /api/family/invite/accept` `{token}` (signed in with the invited address, account
  without a Hub) → `200 Session`. Not signed in: the portal goes to `/signup?invite=<token>`
  (sign-up with `inviteToken`, no beta code, no plan) or `/signin` when `accountExists`.

## Data export

The browser decrypts the export: the service and the Hub never see it in the clear at rest.

1. `POST /api/data/exports` → `202 {"id": "exp_…", "status": "building"}`. The service asks the
   Hub to build the export (the Hub's account export: account, settings, mailboxes without
   passwords, rules, contacts, signatures, templates). The Hub encrypts it with
   `HKDF-SHA256(dek, info = "postern-export-v1")` (AES-256-GCM, the zero-access `seal` format,
   aad `export:<hubUserId>`). The Hub must be unlocked (`423 locked`: unlock first, see above).
2. `GET /api/data/exports` → `[{id, status: "building"|"ready"|"failed"|"expired", createdAt,
   expiresAt, size}]` (kept 7 days).
3. `GET /api/data/exports/{id}/download` → the encrypted bytes (`application/octet-stream`).
4. Browser: encryption password → `GET /api/encryption` → `pwKey` → `K` → `dek` →
   `HKDF(dek, "postern-export-v1")` → `open(key, bytes, "export:" + hubUserId)` → a JSON file
   `postern-export-YYYY-MM-DD.json` saved with a Blob URL.

## Deleting the account

`POST /api/account/delete` *step-up* `{password, confirm: "<the account email>"}` →
`202 {"deletesAt": "…"}`:
- Owner: the subscription is cancelled at the provider without refund, the Hub stops at once,
  its data folder is removed within a minute, backups age out within 30 days (`deletesAt`),
  family members get an email and keep Postern+ accounts without a Hub, the account is closed
  and a confirmation email goes out. Invoices are kept (tax law) with the billing address only.
- Member: only their Hub user and their portal account.
The portal signs out afterwards and shows a "deleted" page.

## App sign-in through the browser

`GET /app/connect?client=…&device=…&redirect_uri=postern://plus-callback&code_challenge=…&public_key=…&state=…&lang=…`
is a portal route (see PLUS-CONTRACTS). The portal:
1. checks the parameters (`redirect_uri` must start with `postern://`; `code_challenge` 43–128
   base64url characters; `public_key` base64 or base64url of a 65-byte P-256 point, optional);
2. makes the user sign in (or sign up) if needed;
3. shows "Open Postern on <device>?" with *Continue* / *Cancel*
   (Cancel → `<redirect_uri>?error=access_denied&state=<state>`);
4. calls `POST /api/app/connect` `{client, device, redirectUri, codeChallenge, publicKey, state}`
   → `200 {"url": "https://<hub>/api/v1/auth/oidc/start?returnTo=…"}` and navigates there.

The Hub signs the browser in through OIDC (silently: the portal session exists), opens its own
`/app-login` page with the same request (`client` mapped: `mac`/`windows`/`desktop` →
`desktop`; `public_key` → `device_key` base64url; `device` → `device_name`), asks for the
encryption password if this tab doesn't hold the account key, and redirects to
`postern://plus-callback?code=…&state=…&hub=<url-encoded Hub URL>`.

The web app: `GET /api/app/webapp` → `200 {"url": "https://<hub>/api/v1/auth/oidc/start?returnTo=/"}`
(the portal's "Open the web app" button).

## OIDC provider (for hosted Hubs only)

- `GET /.well-known/openid-configuration`
- `GET /oauth/authorize` — `response_type=code`, `client_id=<hubid>`, `redirect_uri` exactly
  `<hub url>/api/v1/auth/oidc/callback`, `scope` containing `openid`, `state`, `nonce`,
  `code_challenge` + `code_challenge_method=S256` (required). Signed in and a member of that
  Hub with the encryption password set → redirect with `code`. Not signed in → `/signin?next=…`.
  Not a member → error page. `prompt=none` without a session → `error=login_required`.
- `POST /oauth/token` — `grant_type=authorization_code`, `client_secret_basic` or
  `client_secret_post`, `code`, `redirect_uri`, `code_verifier` → `{access_token, token_type,
  expires_in, id_token}`. Codes live 60 seconds and work once.
- `GET /oauth/jwks` — RS256 public keys.
- `GET /oauth/userinfo` — bearer access token → `{sub, email, email_verified, name}`.
- ID token claims: `iss`, `sub` (account id), `aud` (hub id), `exp` (5 min), `iat`,
  `auth_time`, `nonce`, `email`, `email_verified: true`, `name`, `amr` (`["pwd"]`,
  `["pwd","otp"]`, `["hwk"]`), `postern_role` (`owner|member`).

## Central OAuth redirects for mailboxes

`GET /oauth/google/callback` and `GET /oauth/microsoft/callback`: Google and Microsoft need fixed
redirect URIs, so every hosted Hub uses these. The Hub's `state` is
`<hubid>.<random>.<mac>` where `mac` = first 16 bytes of HMAC-SHA256(hub secret,
`"oauth-state:" + hubid + "." + random`), base64url. The service checks the Hub exists and the
MAC, then answers `302` to `<hub url>/api/v1/oauth/callback/google?<the same query>`; the Hub
finishes the flow as before (its session cookie, its own one-time state record).

## Endpoints for Caddy and the Hubs (not public)

- `GET /internal/caddy/ask?domain=<host>` — `200` if `<host>` is `<hubid>.hub.<domain>` of an
  existing, not deleted Hub (on-demand TLS), else `404`. Loopback only.
- `POST /internal/v1/hubs/{hubid}/delete-account` — the Hub forwards an in-app deletion:
  `Authorization: Bearer <hub secret>`, `{hubUserId}` → `202 {"deletesAt", "manageUrl"}`.
- `POST /internal/v1/hubs/{hubid}/usage` — the Hub reports usage every 15 minutes:
  `{users, mailboxes, storageBytes, indexLocked, version}` → `204`.

## Operator console (`/ops` in the portal)

Only for accounts with the operator flag (set with `plus operator add`), and only with 2FA on
(`403 operator_2fa_required` otherwise; development mode exempt). Never shows mail data.

- `GET /api/ops/overview` → `{customers, hubs: {running, stopped, failed}, trials, active,
  pastDue, readOnly, betaCodes, version}`.
- `GET /api/ops/customers?q=&status=&cursor=` → `{items: [OpsCustomer], next}`;
  `OpsCustomer`: `{accountId, email, name, createdAt, plan, period, status, hubId, hubStatus,
  members, mailboxes, storageBytes, lastSeenAt, suspended}`.
- `GET /api/ops/customers/{accountId}` → `OpsCustomer` + `{audit: AuditEntry[], invoices:
  Invoice[], members: […]}`.
- `POST /api/ops/customers/{accountId}/suspend` `{reason}` / `…/resume` → `200 OpsCustomer`.
  Suspended: portal sign-in blocked, the Hub stops.
- `POST /api/ops/customers/{accountId}/plan` `{plan?, period?, status?, trialEndsAt?}` →
  `200 OpsCustomer` (extend a trial, comp a plan).
- `POST /api/ops/customers/{accountId}/resend-verification` → `200 {}` (resends a pending
  email-change code, or a fresh "finish signing up" link).
- `POST /api/ops/hubs/{hubid}/restart` → `200 {}`.
- `GET /api/ops/hubs` → `[{id, ownerEmail, status, health: {ok, version, users, mailboxes,
  storageBytes, indexLocked, checkedAt, error}}]`.
- `GET /api/ops/beta-codes` → `[{code, note, maxUses, uses, createdAt, expiresAt}]`;
  `POST /api/ops/beta-codes` `{code?, note, maxUses, expiresAt?}` → `201`;
  `DELETE /api/ops/beta-codes/{code}` → `204`.
- `GET /api/ops/audit?cursor=` → `{items: AuditEntry[] with accountEmail, next}`.
- Development only (`POSTERN_PLUS_ENV=development`): `POST /api/ops/dev/clock`
  `{subscriptionId, event: "trial_end"|"renewal"|"period_end"|"grace_end"|"read_only_end"}`
  runs that lifecycle step now (for tests).

## Error codes the portal translates

`unauthorized`, `forbidden`, `not_found`, `conflict`, `gone`, `rate_limited`, `csrf`,
`invalid_request`, `reauth_required`, `code_invalid`, `beta_code_invalid`, `password_weak`,
`email_taken`, `card_declined`, `insufficient_funds`, `card_invalid`, `too_many_members`,
`no_seats_left`, `hub_unavailable`, `locked`, `operator_2fa_required`, `turnstile_failed`,
`suspended`, `internal`.

## Where the implementation differs from the first draft of this contract

- **Hub sockets instead of ports.** In production every Hub listens on a Unix socket
  (`/run/postern-hubs/<id>/hub.sock`) that only Caddy and the service can reach; there is no
  port range. The local provisioner (development, tests) still uses `127.0.0.1:8800–8899`.
- **App sign-in may ask once more.** After the OIDC sign-in, the Hub's `/app-login` page asks
  for the encryption password when the browser tab doesn't hold the account key yet (the Hub
  never sees the password; the page derives the keys). A tab that just set or unlocked the
  password in the portal still asks, because the portal and the Hub are different origins.
- **Encryption recovery** relays to the Hub's own public recovery endpoints
  (`/api/v1/auth/recover/begin|finish`); a recovery key that doesn't match answers
  `403 forbidden` with the message "That recovery key doesn't match."
- **Suspension** (operator) stops an owner's Hub process; a suspended member's Hub user is
  disabled. Resuming starts or enables them again.
- **Passkeys** need a domain name: when `POSTERN_PLUS_URL` is an IP address (tests),
  `/api/config` says `passkeys: false` and the passkey endpoints answer `404`.

## Hub side (hosted mode)

See [ARCHITECTURE.md](ARCHITECTURE.md#hub-in-hosted-mode) for `POSTERN_HOSTED=1`, the Hub's
`/api/v1/plus` endpoints for the apps and the service → Hub API under `/hosted/v1/`.
