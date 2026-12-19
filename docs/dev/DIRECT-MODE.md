# Direct mode: apps are real mail clients, the Hub is the control plane

Status: design for the v0.3 rework. Read with [CONTRACT.md](CONTRACT.md).

## 1. The idea

- **Apps (desktop, mobile) connect directly to Gmail / Outlook / IMAP / JMAP**, keep
  their own local copy of the mail and work like any normal mail client.
- **The Hub syncs everything else**: your account, the mailbox credentials (set up
  once), signatures, spaces, tags, rules, templates, drafts, settings, and per-message
  marks (snooze, pin, mute, follow-up, screener).
- **The Hub watches** every inbox with an instant IMAP IDLE "doorbell" and sends
  push pings, runs rules, wakes snoozes, fires follow-ups and sends scheduled mail
  (things that must happen while every device is off). It does **not** keep a copy of
  your mailboxes — except while you use the **web app**, which can't reach mail
  servers itself and therefore uses the Hub's engine.

## 2. One engine, two modes

The Go mail engine (`internal/mail` + `providers` + `compose` + `automation`) runs in
two places:

| | Hub mode (server) | Client mode (on a device) |
|---|---|---|
| Binary | `hub serve` | `hub engine ...` (desktop sidecar) / Go library via gomobile (mobile) |
| Users | many | exactly one (the signed-in Hub user) |
| Auth | platform (passwords, passkeys, ...) | a random local token (`clientmode`) |
| Mail sync | **watch mode** (default) or **full mode** (web) | full, direct to providers |
| Control-plane data (§3) | authoritative | mirrored from the Hub feed; writes proxied to the Hub |
| Rules, notifications, snooze/follow-up scheduler, send-later | yes | **no** (Hub only — single executor) |
| Serves the web UI | yes | yes (desktop loads the UI from the local engine) |

The UI and `@postern/core` stay single-base: in client mode they talk only to the
local engine, which serves mail-plane routes itself and **reverse-proxies control-plane
routes to the Hub** (with the device's Hub token), and exposes one merged change feed.

## 3. Planes: who owns what

**Control plane (Hub-authoritative, synced to every engine):** user, devices, settings,
deviceSettings, mailbox *configuration + credentials*, identities, spaces, tags, splits,
rules, templates, drafts, outbox (send/undo/send later), uploads, **marks**, **senders**,
**folderPrefs**, invites/admin/account/pairing/push registration, AI config.

**Mail plane (each engine, from providers):** folders, messages, threads, bodies,
attachments, image proxy, search & suggestions, counts, contacts *statistics*,
mailbox *sync status*, commands that change mail state at the provider
(read/flag/archive/trash/spam/move/tag/delete/markAllRead, view.markAllRead), unsubscribe, invite RSVP,
compose prefill & Smart From suggestion, rules test/apply on existing mail.

### Route table (client-mode engine)

Proxied to the Hub verbatim (method + path + query + body; `Authorization: Bearer <device token>`):
`/api/v1/auth/*`, `/api/v1/setup`, `/api/v1/account*`, `/api/v1/devices*`,
`/api/v1/pairing*`, `/api/v1/settings`, `/api/v1/admin/*`, `/api/v1/mailboxes`
(GET/POST), `/api/v1/mailboxes/{id}` (PATCH/DELETE), `/api/v1/mailboxes/{id}/credentials`,
`/api/v1/mailboxes/discover`, `/api/v1/mailboxes/oauth/*`, `/api/v1/identities*`,
`/api/v1/spaces*`, `/api/v1/tags*`, `/api/v1/splits*`, `/api/v1/rules` and
`/api/v1/rules/{id}` (CRUD only), `/api/v1/templates*`, `/api/v1/drafts*`,
`/api/v1/outbox*`, `/api/v1/uploads*`, `/api/v1/marks`, `/api/v1/senders`,
`/api/v1/ai/config`, `PATCH /api/v1/folders/{id}`, `POST /api/v1/folders` (Hub creates
the folder at the provider; engines see it on their next sync).

Served locally by the engine: `/api/v1/info` (local variant, §6), `/api/v1/sync/*`,
`/api/v1/ws`, `GET /api/v1/mailboxes` is **local** (Hub config merged with local sync
status — overrides the proxy rule above for GET), `/api/v1/mailboxes/{id}/resync`,
`/api/v1/folders` (GET), `/api/v1/threads*`, `/api/v1/counts`, `/api/v1/messages/*`,
`/api/v1/attachments/*`, `/api/v1/proxy/image`, `/api/v1/search/*`, `/api/v1/commands`,
`/api/v1/contacts*`, `/api/v1/compose/*`, `/api/v1/rules/test`, `/api/v1/rules/{id}/apply`,
`/api/v1/ai/summarize`, `/api/v1/ai/draft` (the engine collects the thread text and
calls the Hub's AI endpoint with `content`), `/api/v1/auth/local` (§6), and the web UI.

Commands in client mode: mail-state commands go to the provider directly; the Hub-owned
ones are written through: `thread.snooze/pin/mute/followUp` → `POST {hub}/api/v1/marks`;
`sender.vip/block/allowImages/screen` → `POST {hub}/api/v1/senders`. Both are also applied
to the local mirror immediately (optimistic) and confirmed by the feed.

## 4. Stable identities across engines

- **Mailbox, identity, space, tag, split, rule, template, draft, outbox IDs** are created
  by the Hub and mirrored unchanged.
- **Folder IDs are deterministic**: `fld_` + first 26 chars of lowercase base32 (no
  padding) of `sha256(mailboxId + "\x00" + folderRemoteId)`. Every engine computes the
  same ID for the same remote folder, so rules, folder prefs and moves agree.
- **Message IDs are deterministic**: `msg_` + same encoding of
  `sha256(mailboxId + "\x00" + MessageRef.Key())`.
- **Thread IDs are local** to each engine (random). Cross-engine thread state therefore
  never uses thread IDs; it uses **marks keyed by Message-ID header** (§5).
- Notifications carry `messageIdHeader`; clients resolve them locally with
  `GET /api/v1/threads/lookup?messageIdHeader=…` → `{threadId, messageId}`.

## 5. New control-plane entities

```ts
// Per-message state keyed by the normalized Message-ID header (lowercase, no <>).
// A thread is pinned/muted/screened if ANY of its messages is; snoozedUntil and
// followUpAt are the max over its messages.
interface Mark {
  id: ID;                 // "mrk_" + base32(sha256(messageIdHeader))[:26]
  messageIdHeader: string;
  pinned: boolean;
  muted: boolean;
  screened: boolean;
  snoozedUntil?: ISODate;
  followUpAt?: ISODate;
  followUpSetAt?: ISODate;
  updatedAt: ISODate;
}
// POST /api/v1/marks {updates: MarkUpdate[]} → {marks: Mark[]}; GET /api/v1/marks → {marks}
// Absent field = unchanged; null clears snoozedUntil/followUpAt.
interface MarkUpdate {
  messageIdHeaders: string[];
  pinned?: boolean; muted?: boolean; screened?: boolean;
  snoozedUntil?: ISODate | null; followUpAt?: ISODate | null;
}
// Hub keeps marks small: rows with no state left are deleted (change-log delete).

// Per-sender decisions (contact *statistics* stay local to each engine).
interface Sender {
  id: ID;                 // "snd_" + base32(sha256(lowercase email))[:26]
  email: string;
  vip: boolean; blocked: boolean; allowImages: boolean;
  screening: "allowed" | "blocked" | "pending" | "none";
  updatedAt: ISODate;
}
// POST /api/v1/senders {email, vip?, blocked?, allowImages?, screening?} → Sender; GET → {senders}

interface FolderPref { id: ID /* folder id */; mailboxId: ID; favorite: boolean; hidden: boolean; sortOrder: number }
// Written by PATCH /api/v1/folders/{id}; GET /api/v1/folder-prefs → {folderPrefs}
```

Change-log entities: `mark`, `sender`, `folderPref` (all mail-core-owned on the Hub).
Bootstrap keys: `marks`, `senders`, `folderPrefs`.

**Drafts** gain `inReplyToHeader?: string` and `referencesHeader?: string[]` (filled by
the engine that created the reply from its local copy) so the Hub can build a correct
reply without having the original message. Forwarding original attachments: the local
engine's prefill copies them into Hub uploads and returns their `attachmentIds`.

**AI**: `POST /ai/summarize|draft` accept optional `content: string` (thread text); when
present the Hub uses it instead of looking up the thread.

**MailNotification** gains `messageIdHeader?: string`.

## 6. Credentials vault (Hub) and local auth (engine)

- `GET /api/v1/vault/mailboxes` (authed, native or desktop device sessions only — not
  browser cookie sessions) → `{mailboxes: VaultMailbox[]}`; every call is recorded as a
  security event `vault_access` with the device name.
  ```ts
  interface VaultMailbox {
    mailboxId: ID; provider: ProviderKind; email: string;
    imap?: ServerConfig; smtp?: ServerConfig; username?: string; password?: string; // password mailboxes
    jmapSessionUrl?: string; token?: string;                                           // JMAP
    oauth?: { tokenUrl: string; clientId: string; clientSecret?: string; refreshToken: string;
              scopes: string[]; imapScopes?: string[] };                               // gmail / microsoft
    updatedAt: ISODate;
  }
  ```
  Devices hold these credentials (sealed with their local vault key) so mail keeps
  working while the Hub is unreachable; revoking a device wipes them. Google refresh
  tokens are stable; Microsoft rotates them but older ones stay valid, so several holders
  are fine. A `mailbox` change in the feed means "re-fetch the vault entry".
- Engine local auth: the engine generates a random local token at start. Native clients
  send it as `Authorization: Bearer`; the desktop loads `GET /api/v1/auth/local?token=…`
  once, which sets an HttpOnly cookie `mc_local` for the engine origin and redirects to `/`.

`GET /api/v1/info` from an engine returns the Hub's `HubInfo` plus
`mode: "engine"`, `hubUrl: string`, `engineVersion: string`. From the Hub,
`mode: "hub"`. The web app in engine mode hides sign-in/setup, passkey management
(WebAuthn is bound to the Hub's origin) and opens OAuth/device-code links externally.

## 7. Hub mail engine: watch mode vs full mode

Per user, setting `AccountSettings.hubMailCopy: "auto" | "always"` (default `auto`). With
`auto`, three stages follow the user's last web app use (a browser-cookie session) or watch app
use (a `watchos` token on the same paths); "web use" below means either:

1. **full mode**, for 7 days (and always with `always`): all folders, bodies, search, what
   the web app needs.
2. **watch mode, copy kept**, until `POSTERN_HUB_MAIL_COPY_DAYS` (default 30) after the last web
   use: each mailbox syncs **only its inbox, headers of the last 7 days, no bodies**. That
   is enough for notifications, rules, mute, blocked senders, screener, follow-up reply
   detection and snooze wake-ups. Everything else of the copy stays as it was (frozen), and
   the full-mode sync cursor is kept (`mail_mailboxes.full_sync_state`).
3. **watch mode, copy dropped**, after `POSTERN_HUB_MAIL_COPY_DAYS`: everything outside the recent
   inbox is pruned and the saved cursor is discarded.

Returning to the web app switches back to full mode at the first web request. In stage 2 the
mailbox **catches up from the saved cursor** (it stays "live", nothing is announced as a
backfill, mail synced by the catch-up is not notified); in stage 3 a newest-first backfill
starts again. A provider that no longer accepts a cursor that old (Gmail history) resyncs by
itself. `POSTERN_HUB_MAIL_COPY_DAYS` below 7 shortens stage 1 to that many days. Device engines
always sync fully. `core.ActivityReader` (implemented by platform) tells mail-core when a
user last used the web app. Code: `hub/internal/mail/syncmode.go`.

## 8. Instant new-mail doorbell

- IMAP/JMAP mailboxes: IDLE / EventSource (already instant).
- **Gmail (OAuth)**: `Watch` = IMAP IDLE on `imap.gmail.com:993` INBOX with XOAUTH2 using
  the same access token (scope `https://mail.google.com/` covers IMAP).
- **Microsoft (OAuth)**: `Watch` = IMAP IDLE on `outlook.office365.com:993` INBOX with
  XOAUTH2 using a token for `https://outlook.office.com/IMAP.AccessAsUser.All`, minted from
  the same refresh token (`provider.Credentials.IMAPOAuth`). The device-flow consent
  requests that scope too.
- If IMAP is disabled for the account (some Microsoft 365 tenants), `Watch` returns
  `ErrNotSupported` and the engine falls back to polling (30–45 s).
Target: new mail → Hub notices (~1 s) → push via relay/WebSocket → device (2–3 s total).

## 9. Client-mode engine interfaces (Go)

- `mail.NewWithOptions(d, registry, mailapi.Options{Mode: mailapi.ModeClient, Control: …, Credentials: …})`;
  `mail.New` = Hub mode. In client mode mail-core does not register control-plane
  routes, does not run automation/notifications/scheduler, builds adapters from
  `Credentials`, and implements `mailapi.Mirror` so `clientmode` can apply Hub changes.
- `clientmode` (package `hub/internal/clientmode`) owns: Hub link (bootstrap + changes +
  WebSocket from the Hub, vault fetches), mirroring into mail-core (`Mirror`) and into its
  own `client_mirror` table (user, device, settings, deviceSettings, rules, templates,
  drafts, outbox, hub info), re-emitting every mirrored change into the local change log,
  the reverse proxy, local `/sync/*`, `/ws` (local hints + relayed Hub `notification`,
  `pairing.request`, `session.revoked`), local auth, `/info`, and serving the web UI.
- CLI: `hub engine --hub URL --data-dir DIR [--listen 127.0.0.1:0]` with the device token in
  env `POSTERN_HUB_TOKEN` (or `--token-file`). When ready it prints exactly one JSON line to
  stdout: `{"event":"ready","url":"http://127.0.0.1:PORT","token":"<local token>"}`. On a
  revoked/invalid Hub token it prints `{"event":"signedOut"}`, wipes local data and exits 3.
- Library for mobile (gomobile-compatible, package `postern/hub/engine`):
  `func Start(configJSON string) (string, error)` → `{"url":…,"token":…}`;
  `func Stop()`; `func Status() string`. Config JSON:
  `{"hubUrl","hubToken","dataDir","deviceName"}`. Same behavior as the CLI.

## 10. Verification targets

- Hub e2e (existing 20 steps) still passes in Hub/full mode.
- New e2e: Hub (watch mode) + devmail + a client-mode engine: credentials arrive via the
  vault, mail syncs directly from devmail into the engine, a new mail triggers a Hub
  notification within 3 s, snooze set on the engine wakes via the Hub, rules run once
  (Hub), settings/tags changed on the Hub appear in the engine feed, revoking the device
  wipes the engine.
- Desktop: login via app-login, engine starts, UI loads from the engine, mail visible.
- Mobile (iOS simulator dev build): engine starts in-process, mail visible directly.

## 11. Offline-first devices (v0.4)

Goal: a device engine is a **complete standalone mail client**. The Hub is needed only
for credential sync (new devices, credentials changed elsewhere) and the always-on
extras. If the Hub is unreachable, everything on a device keeps working; changes sync
when it's back.

| Needs the Hub | Works on a device without the Hub |
|---|---|
| First sign-in / pairing of a **new** device; the web app; push to **sleeping** phones; (re)connecting a **Google** mailbox (OAuth redirect lands on the Hub); account, devices, admin, invites | Reading, search, receiving (IDLE), all mail actions, **sending** (incl. undo), drafts, snooze/pin/mute/follow-up, tags, rules, templates, signatures, settings, folder prefs, adding/re-authenticating **password, JMAP and Microsoft** mailboxes, OAuth token refresh |

### 11.1 Write-behind for control-plane writes (clientmode)
- Online (Hub reachable): proxy as today (§3) — the Hub's answer is authoritative.
- Offline (connection refused/timeout, or the Hub marked unreachable): the engine
  **applies the write locally** (optimistic: mirror + mail-core `Mirror.ApplyControl`,
  re-emitted into the local change log so the UI updates), **stores the request** in a
  durable FIFO queue (`client_outbox`: method, path, body, created) and answers with the
  same response shape the Hub would (the optimistic entity; status 200/204).
- Creates use **client-generated IDs** (`id` in the request body, normal prefixed IDs);
  the Hub honours them and treats a repeated create with the same id as idempotent
  (returns the existing entity). PATCH/PUT are idempotent; DELETE of a missing id is 204.
- **Replay** in order as soon as the Hub is reachable (WebSocket reconnect or a probe
  every 15 s). 2xx → done (the Hub feed then brings the authoritative state). 409 on a
  draft (`baseUpdatedAt` mismatch) → keep both: the local version becomes a new draft
  titled "(conflict) …". Other 4xx → drop the request, restore the Hub's version from the
  next bootstrap, and emit a `system` notification "A change couldn't be saved: …".
  Network errors → stop and retry later (order preserved).
- Last change wins between devices (arrival order at the Hub); settings merge per key.
- Engine status: `/api/v1/info` (engine mode) adds `hubOnline` and `pendingChanges`; the
  local WebSocket sends `{type:"engine.status", hubOnline, pendingChanges, lastSyncAt}`
  whenever either changes.

### 11.2 Sending from the device
- `POST /drafts/{id}/send` is **handled by the engine** in client mode (not proxied):
  - immediate send (incl. the undo window): a **local outbox** in the engine (compose
    runs in client mode with its own outbox/scheduler); after the undo window the engine
    builds the MIME and sends through its own adapter, appends to Sent if needed, marks
    the original answered, records Smart From history locally, then deletes the draft
    (write-behind) and sets a follow-up mark if requested (write-behind).
  - **send later**: if the Hub is reachable → hand it to the Hub (`POST
    /api/v1/outbox/adopt`, below); the Hub owns it. If not → the device owns it and hands
    it over as soon as the Hub is reachable and the send time hasn't passed; if it's due
    while the Hub is still unreachable and the engine runs, the device sends it.
    Exactly one owner at a time; the Message-ID is fixed when scheduling, and both sides
    skip a send whose Message-ID is already in Sent.
- Local outbox items appear in `/outbox` and the feed like Hub items, with
  `owner: "device"` (Hub items have `owner: "hub"`).
- `POST /api/v1/outbox/adopt` (Hub): `{draft: DraftInput & {id}, messageIdHeader, sendAt,
  followUpAt?}` → OutboxItem with `owner:"hub"`. Idempotent on `messageIdHeader`.

### 11.3 Automation while the Hub is away
- **Rules**: the Hub runs them. A device runs them itself only for new mail that arrives
  while the Hub has been unreachable for more than 2 minutes (rule actions are idempotent,
  so a later Hub run does no harm).
- **Notifications**: a running engine shows its own notification (local WebSocket
  `notification`) for new inbox mail only while the Hub is unreachable; otherwise the
  Hub's notification is relayed as today (no duplicates).
- Snooze/follow-up display is time-based on every engine; a device also fires the
  snooze/follow-up notification itself while the Hub is unreachable.

### 11.4 Credentials
- Devices keep and refresh their cached credentials on their own (already the case).
- **Upsync**: whenever a device obtains new credentials — re-authentication (password,
  app password, JMAP token, Microsoft device code) or a rotated OAuth refresh token — it
  sends them to `PUT /api/v1/vault/mailboxes/{id}` (write-behind when offline):
  `{password?, token?, username?, imap?, smtp?, oauth?: {refreshToken}, obtainedAt}`.
  The Hub keeps the newest (`obtainedAt`), updates its own adapter, bumps the mailbox
  (`mailbox` change) and every other device re-fetches the vault entry.
- **Offline re-auth / add**: `PUT /mailboxes/{id}/credentials` and `POST /mailboxes` for
  password/JMAP mailboxes, and the Microsoft device-code flow (client id and tenant cached
  from the vault), are handled locally by the engine when the Hub is unreachable (verify
  with the adapter, store sealed locally, start syncing, queue the Hub write). Google
  needs the Hub.
