# Developer contract

Read this before changing code. It defines who owns what, the conventions both
sides of the API follow, and how the parts fit together.

## 1. Layout & ownership

| Path | Owner | What |
|---|---|---|
| `packages/protocol/` | **shared contract** | API types, endpoints, sync & WebSocket messages, settings. Source of truth. |
| `hub/cmd/hub`, `hub/internal/{app,config,store,changelog,core,deps,httpx,api,vault,ids,version,provider}` | **skeleton** | Shared foundation. Change only additively and carefully. |
| `hub/internal/platform/**`, `hub/internal/webui/**` | **platform** | Accounts, auth (password, TOTP, passkeys, OIDC, app-login, pairing, invites), sessions, devices, settings, admin (users, invites, status, hub settings), security events, WebSocket, push delivery (Web Push + relay + UnifiedPush), `/sync/*`, CLI (`admin`, `backup`, `restore`, `doctor`, `keygen`, `rotate-key`), scheduled backups, change-log compaction, serving the web app. |
| `hub/internal/mail/**` except `compose/`, `automation/` | **mail-core** | Mailboxes (add/discover/OAuth/device flow/credentials), provider app config, sync engine & Sink, MIME parsing, bodies, attachments, sanitizing, image proxy, threading, search (query language + FTS5), thread lists, counts, commands & action pipeline, snooze/follow-up scheduler, splits/categories, screener, identities, spaces, tags, contacts, phishing hints, calendar invite parsing, notification decisions, sync-health. Implements `mailapi.Core`. Owns the wiring in `mail.go`. |
| `hub/internal/mail/compose/**`, `hub/internal/mail/automation/**` | **mail-compose** | Uploads, drafts, compose prefill & Smart From, outbox/undo send/send later, MIME building, sending, templates; rules (CRUD/test/apply/evaluate new mail), one-click unsubscribe, calendar RSVP replies, AI assist. Uses `mailapi.Core`; implements `mailapi.Automation` + `mailapi.CommandHandler`. |
| `hub/internal/mail/mailapi/` | **shared (mail-core + mail-compose)** | Go mirrors of mail protocol types and the Core/Automation interfaces. Additive changes only; both sides must agree. |
| `hub/internal/clientmode/**`, `hub/engine/**` | **engine** | Direct mode device engine: Hub link, mirror, reverse proxy, local auth/sync/WebSocket, `hub engine` CLI, gomobile library. See [DIRECT-MODE.md](DIRECT-MODE.md). |
| `hub/internal/providers/**`, `hub/cmd/devmail` | **providers** | Adapters: IMAP+SMTP, Gmail API, Microsoft Graph, JMAP; autodiscovery; `devmail` local test mail server. |
| `packages/core/`, `apps/web/` | **web** | Platform-neutral TS client (API client, sync engine, stores, outbox) and the React web app. |
| `apps/mobile/` | **mobile** | Expo app (uses `packages/core`). |
| `apps/desktop/`, `relay/`, `deploy/`, `scripts/`, `docs/` (except `docs/dev`), `LICENSE.md`, `README.md` | **ship** | Electron app, push relay, packaging, docs. |

Rules for parallel work:
- Stay inside the paths you own. If you need something from another owner,
  code against the contract (protocol types, `core`, `provider` interfaces) and
  note the requirement in your final report.
- Go: run `go build`, `go vet` and `go test` for **your** packages
  (e.g. `go test ./internal/mail/...`). `go build ./...` may fail while other
  subsystems are mid-change; that is fine until integration.
- Go: **never run `go mod tidy`**. Add a dependency with `go get module@version`.
- SQL migrations: add files to `hub/internal/store/migrations/` using your
  number range only — core `0xxx`, platform `1xxx`, mail-core `2000-2499`,
  mail-compose `2500-2999`, clientmode `3000-3999` (device engine tables; they
  also exist, empty, in a Hub database). Never edit a committed migration. Don't reference
  another subsystem's tables with foreign keys.
- Hub-wide secrets (OAuth client secrets, VAPID private key, relay secret) are
  stored in the `kv` table under keys `secret:<name>` with value
  `base64(vault.SealHub(plaintext, "<name>"))`, so `hub rotate-key` can re-seal
  every `secret:*` entry generically. Non-secret hub settings use other keys
  (`hub:name`, `hub:registration`, `providers:google_client_id`, ...).
- Never commit (`git commit`) — integration handles commits.

## 2. Wiring (Go)

`internal/app.Build` creates, in order: store → vault → changelog → `platform.New(deps)`
(which becomes `deps.Auth`, `deps.Notifier`, `deps.Settings`) → `mail.New(deps, providers.Registry())`
→ `api.New(...)` → `mail.Routes(srv)` → `platform.Routes(srv)` (platform registers the
web-app catch-all `/` last). `app.Run` then runs `platform.Run` and `mail.Run` in
background goroutines and serves HTTP.

Exported APIs that must keep existing (the skeleton calls them):
- `platform.New(*deps.Deps) (*platform.Platform, error)`, `(*Platform).Routes(*api.Server)`,
  `(*Platform).Run(ctx) error`, `Authenticate`, `Notify`, `AccountSetting`,
  `platform.CLI(ctx, *config.Config, cmd string, args []string) error`.
- `mail.New(*deps.Deps, provider.Registry) (*mail.Service, error)`, `Routes`, `Run`.
- `providers.Registry() provider.Registry`, `providers.Discover(ctx, email) (provider.DiscoverResult, error)`.

Cross-subsystem calls go only through `internal/core` interfaces
(`Authenticator`, `Notifier`, `SettingsReader`, `Hooks`) and the change log.

### Bootstrap

`GET /api/v1/sync/bootstrap` (platform) reads `changes.Head()` **first**, then
calls `srv.Bootstrap(ctx, principal)` and merges the result with `cursor` and
`serverTime`. Contributors (`srv.AddBootstrap(key, fn)` inside `Routes`):
- platform: `hub`, `user`, `device`, `settings`
- mail: `mailboxes`, `folders`, `identities`, `signatures`, `spaces`, `tags`, `rules`, `splits`,
  `templates`, `drafts`, `outbox`

### Change log

Every mutation of client-visible state appends a change in the same
transaction: `d.Changes.Upsert(tx, userID, entity, id, payload)` /
`Delete(...)`. Payloads are exactly the protocol types. Entities and emitters:
- platform: `user`, `device`, `settings` (id `account`), `deviceSettings` (id = device id)
- mail: `mailbox`, `folder`, `identity`, `signature`, `space`, `tag`, `thread`, `message`, `rule`, `split`,
  `template`, `draft`, `outbox`, `contact`, `invalidate`
- During a backfill or resync, historical messages are **not** announced one by
  one. The conversations that land in the first 200 rows of a list (inbox, each
  category, folder and tag view) are announced as `thread` changes as they are
  stored (`emitListHeads`), so an open list fills from the top; nothing below that.
  `invalidate` id `counts` (data `{mailboxId}`) follows at most once every 5 s per
  mailbox, `mailbox` upserts carry the progress, and `invalidate` ids `threads` and
  `counts` come **once when the backfill or resync ends** (always, also after a
  restart in between). Per-thread changes are for live changes (new mail, flag
  changes, commands); mail received after the backfill began is live.
- **Backfill-done contract** (`Mailbox.backfill`, `Mailbox.status`; per mailbox, there
  is no per-folder flag). Same code in Hub full mode, Hub watch mode and the device engine
  (`hub/internal/mail/worker.go` `finishStep`):
  - `backfill.done = true` means: every list the server answers for this mailbox (inbox,
    each view, each folder and tag, every page) is complete for the history the server
    intends to hold, and the final `invalidate` `threads` / `counts` of that backfill is in
    the change feed at a **lower seq** than the `mailbox` change that first says `done`
    (same transaction). A client that sees `done` and then refetches gets the full lists.
    "Complete" is about history: mail that arrives or changes at the provider afterwards
    reaches the server with the next sync step, like any live change.
  - It is set only when the provider adapter reports nothing more to fetch in **any**
    folder (`SyncResult.More == false`). Threads are built in the same transaction that
    stores the messages, so nothing lags behind the flag.
  - `backfill.progress` is in [0, 1], never decreases within one backfill, and is 1 exactly
    when `done` is true (an adapter's 1 with more to do is reported as 0.99).
  - `status` is `backfilling` while `done` is false and the mailbox syncs, `live` once it
    is true (`connecting` before the first step; `degraded` / `auth_error` / `paused` win
    over both and leave `backfill` as it was).
  - "The history the server intends to hold": a device engine and a Hub in **full mode**:
    all folders (`POSTERN_BACKFILL_DAYS` limits it if set). A Hub in **watch mode** (no web app
    use, DIRECT-MODE.md §7): the inbox of the last 7 days only; `done` then means that
    window is complete and the Hub's other lists are not a mail copy (empty, or frozen
    while a kept copy waits). Native apps get `backfill` from their own engine.
  - `done` goes back to `false` (and `progress` to 0, status `backfilling`) only when a new
    backfill starts because the server now intends to hold more: watch → full mode without
    a kept copy. That happens **at the web request that causes the switch**, before it is
    answered (`syncmode.go` `startFullCopy`), not at the worker's next step. Watch → full
    with the copy kept (a catch-up from the saved cursor) and an explicit resync keep the
    stored mail and stay `done`.
- New mail on the Hub is announced only after mute and the automation rules ran
  on it, in its final place. Until then its id sits in `mail_unsettled`; a Hub
  that stopped in between announces it (and runs rules, notifies when under an
  hour old) at the next sync step.
- Sync and body downloads emit a `thread` only when its stored summary changed;
  storing an opened body emits the `message` alone.
- Saving a draft whose content equals what is stored writes and logs nothing
  (the answer is the stored draft, same `updatedAt`).

### Mail API additions (data path)

All optional for clients; the Go types are in `hub/internal/mail/mailapi`,
the protocol mirrors in `packages/protocol` (owned elsewhere).

- `ThreadSummary.sortKey` (ISO time): `max(lastMessageAt, bumpedAt)`, the key
  every thread list is ordered by (`pinned` first in the inbox). Clients merge a
  changed thread into a list by it.
- Command `command.restore {commandId}` (capability `commandRestore`, mail/restore.go):
  takes back an earlier command of the same engine. Each command that moves messages or
  changes their read state journals folders and seen state before and after (`mail_undo`,
  30 days); restore puts back the messages that are still where the command put them.
  It may be queued behind the command it takes back.
- `thread.moveToInbox` / `thread.move` leave messages that are in Trash or Spam there
  (unless `view` says the command came from that list, or nothing else would move).
- Provider queue (`mail_ops`): in order per message. An operation the server refuses
  (`provider.RefusedError`) or that waits for its messages is passed by operations on other
  messages; an outage holds the whole queue. A refused one is undone after about an hour.
- Moves into another mailbox are rows in `mail_moves` (mail/crossmove.go).
- `CommandBatchResult.cursor` (number): the user's change-feed position right
  after the batch. A client that has pulled up to it holds every change the
  batch caused.
- `ThreadDetail.newestBody` (`MessageBody`): the newest non-draft message's
  body, identical to `GET /messages/{id}/body` without parameters; present only
  when already stored and at most 128 KB.
- `Mailbox.statusMessage`: one complete plain sentence for people ("This
  mailbox is full at the provider. Free up space there and syncing continues."), chosen by
  the kind of failure, with no prefix and no raw error text; show it as is. The
  raw error is in the log and `lastError` only.
- `POST /api/v1/mailboxes/check` (authed), body `{"mailboxId"?: ID}` or none
  (every mailbox of the user): asks for new mail now. Answers 200
  `{"mailboxIds": ID[]}` at once (the mailboxes being checked; paused ones and
  ones waiting for new credentials are left out), 404 for a mailbox that is not
  the user's. Results arrive through the change feed. The device engine serves it
  locally. On `GET /mailboxes`, `checkPending` is true until the worker finishes
  all pages of the requested check or stops for a pause or rejected sign-in.
  `lastSyncAt` advances on each page.
- `GET /threads` and `GET /counts` answer `Cache-Control: private, no-cache`
  with a weak `ETag` (a hash of the exact body, so per user and per query by
  construction) and 304 to a matching `If-None-Match`.
- `POST /drafts/{id}/send` also takes `draft` (a `DraftInput`, saved first,
  exactly like `PUT /drafts/{id}`, `baseUpdatedAt` included; one round trip for
  save and send) and `baseUpdatedAt` (without `draft`: the version the sender
  last saved; a newer stored draft answers 409 `conflict` with
  `details.draft` and nothing is sent). Both optional. The Hub lists capability
  `sendWithDraft` in `/info`; the device engine ignores both fields and never lists it.
- Saving a draft that is already in the outbox (queued, sending, failed or recently sent)
  answers 409 `already_sending` with `details.item` (the `OutboxItem`): the composer closes as
  sent instead of saving the text as a second draft. A send without an answer from the provider
  stays `scheduled` with an `error` while the Hub looks for it in the Sent folder; where nothing can
  prove it, it is `failed` with `maybeSent: true` and only the person's own send-now repeats it.
- Signature library (capability `signatureLibrary`, mail-core `signature_library.go`): GET/POST
  `/signatures`, PATCH/DELETE `/signatures/{id}` with `LibrarySignature {id, name, html,
  sortOrder, updatedAt}`; at most 100 per person, html cleaned like signatureHtml, 1 MiB each.
  Addresses refer to entries by `signatureNewId` / `signatureReplyId`; `Identity.signatures` is
  the copy of the entries an address uses or used. A write of that list (older apps) edits or adds
  entries and unassigns what it leaves out; it never deletes. A change to an entry is emitted as
  `signature`, then `identity` for every address it changes. Signatures from before the library
  are moved into it once per identity row (`mail_identities.signature_library`), on the Hub only;
  a device engine mirrors the Hub's.
- Rich text (docs/dev/COMPOSE-HTML.md): `Identity.composeFont` (a §4 key, "" = default) and
  `Identity.composeFontSize` (12, 18 or 24 px; 0 = normal) on GET/POST/PATCH
  `/identities`; anything else is 400 `invalid_request`. The Hub wraps the user's text in that
  font at send. `DraftInput.plainText: true` marks a plain-text draft (`text` is the body,
  `html` is ""), sent as `text/plain; format=flowed; delsp=no` only;
  `POST /compose/prefill` with `plainText: true` answers `text` (attribution line, `> `
  quoted lines, `-- ` signature) and `html: ""`.
- `Attachment.sizeEstimated: true` (omitted otherwise): the part was left out of the stored
  source (D-010) and not downloaded yet, so `size` is an estimate.
- `GET /attachments/{id}?thumb=<px>`: a thumbnail of an image attachment. `px`
  is a positive integer, rounded up to one of 64, 128, 256, 512, 1024 (larger
  values give 1024); the longer side of the answer is that size, aspect kept.
  PNG and GIF (first frame) answer `image/png`, JPEG answers `image/jpeg`. The
  original is answered instead (its own type) when the attachment is not one of
  those types, already fits, is over 25 MB or 16 megapixels, or does not decode.
  A non-numeric `px` is 400. Works with the signed `sig`/`exp` links too.
  Thumbnails are kept next to the message after the first request.
- Large IMAP messages are stored without their large attachment parts
  (text first); such a part is downloaded the first time it is opened through
  `GET /attachments/{id}` and kept. `Attachment.size` of a part not yet
  downloaded is an estimate. `GET /messages/{id}/raw` always answers the whole
  message.

### Database rules (mail-core)

- Folder counters (`mail_folders.local_total`, `local_unread`) and
  `mail_thread_labels` are kept by triggers (migration `2300_mail_data_path.sql`):
  never write them by hand. A backfill's end recounts the counters as self-repair.
  Later mail-core files: `2310` (`mail_messages.stale_since`, leftovers of a folder
  reset), `2320` (`mail_unsettled`, new mail not yet announced), `2330`
  (`mail_attachments.section`, parts fetched on demand). `2340` (`mail_known_ids`,
  Message-IDs an account already had: removed rows and notified mail, kept 7 days).
- Planner statistics: `store.Optimize` (on open, hourly, every 10 backfill steps)
  and `store.Analyze` (once at the end of a backfill), both sampled
  (`analysis_limit` 1000). Never run a plain `ANALYZE` elsewhere. Hot queries
  must stay fast without statistics: write the owner filter as `+user_id` where
  a better index exists.
- WebSocket `changes` hints are sent by platform on every commit for the user
  (it subscribes with `d.Changes.Subscribe(userID)`).

### Notifications

Mail decides *whether* to notify (settings `notifyMode`, mailbox `notify`, VIPs,
rules, muted threads, quiet hours, screener; only mail that is genuinely new: unread,
recent, never had by the account, at most once per Message-ID) and calls `d.Notifier.Notify(ctx, n)`.
Platform delivers: WebSocket `notification` to connected sessions, Web Push to
browser subscriptions, relay push to mobile devices (respecting
`notifyPreviewOnMobile`), UnifiedPush endpoints.

### Mail-internal wiring

`mail.New(d, registry)` (mail-core) constructs `compose.New(d, core)` and
`automation.New(d, core)` passing itself as `mailapi.Core`, calls their
`Routes` from its own `Routes`, runs their `Run` from its own `Run`, calls
`automation.OnNewMessages` after storing newly arrived mail, and routes the
command types `thread.unsubscribe` and `invite.respond` to
`automation.HandleCommand`. Bootstrap keys: mail-core → `mailboxes`, `folders`,
`identities`, `signatures`, `spaces`, `tags`, `splits`; compose → `templates`, `drafts`,
`outbox`; automation → `rules`. `Counts.views` omits `drafts`/`scheduled`
(clients count them from bootstrap/changes).

### Push relay API (Hub → relay, implemented by `relay/`, called by platform)

- `POST {POSTERN_RELAY_URL}/v1/register` body `{"hubName": "...", "version": "..."}`
  → `{"hubId": "...", "hubSecret": "..."}` (Hub stores the secret as `secret:relay`).
- `POST {POSTERN_RELAY_URL}/v1/push` header `Authorization: Bearer <hubSecret>`, body
  `{"hubId": "...", "messages": [{"platform": "ios"|"android", "token": "...",
  "payload": RelayPushPayload, "collapseKey": "...", "priority": "high"|"normal"}]}`
  → `{"results": [{"token": "...", "ok": true, "error": "...", "unregistered": false}]}`.
  `unregistered: true` means the device token is dead: delete the registration.
- A payload of type `badge` (iOS only, `badge` required) sets the app icon's
  number and shows nothing. The Hub sends it when the inbox's unread count
  changes, while it holds the whole inbox.
- On iOS, `mail` and `badge` pushes also carry `content-available`: the app is
  woken briefly to fetch new mail, or to clear notifications for mail read
  elsewhere. iOS doesn't promise the wake-up.
- `GET {POSTERN_RELAY_URL}/healthz` → 200.
The relay never receives mail content unless the user enabled
`notifyPreviewOnMobile` (then title/body carry sender and subject).

## 3. JSON conventions (Go side)

- Field names exactly as in `packages/protocol/src/index.ts` (camelCase).
- **Slices that the protocol types as arrays must encode as `[]`, never `null`.**
  Initialize them (`make([]T, 0)`) before encoding.
- Optional protocol fields (`foo?:`) → `omitempty`. Fields typed `X | null` →
  pointer without omitempty.
- Timestamps: `store.FormatTime(t)` / `store.TimeLayout` (UTC, ms precision).
- Errors: return `*httpx.Error` from handlers (`httpx.BadRequest`, `httpx.NotFound`,
  ...). Codes are the protocol `ErrorCode` values.
- IDs: `ids.New(ids.Thread)` etc.
- Handlers use `api.Server.Handle("METHOD /path/{param}", access, h)` and
  `r.PathValue("param")`. Non-GET requests are already CSRF-checked by the server.
- Authorization: every query is scoped by `principal.UserID`. A resource owned by
  another user is reported as `not_found` (never `forbidden`).

## 4. Security invariants

- Provider credentials and tokens are stored only as `vault.Seal(...)` output
  (aad like `mailbox-cred:<mailboxId>`), are never logged and never returned by
  the API.
- Message bodies, raw messages and attachments at rest: sealed per user with
  the vault before writing to `config.BlobDir()`.
- Passwords: Argon2id. Session tokens: random 32 bytes, store only `ids.Hash(token)`.
- HTML mail is sanitized on the Hub (allow-list sanitizer) **and** rendered by
  clients in a sandboxed iframe/WebView without scripts.
- Remote content goes through `/api/v1/proxy/image` (signed URLs, size and type
  limits, no cookies, no referrer). Blocked by default per settings.
- SSRF: the image proxy, unsubscribe and autodiscovery requests must refuse
  private/loopback/link-local addresses unless `POSTERN_DEV` is set.

## 5. Local development

```sh
# Terminal 1: local test mail server (IMAP :1143, SMTP :1025, seeded accounts, password "devpass")
cd hub && go run ./cmd/devmail
# Terminal 2: the Hub (dev mode, data in ./data)
cd hub && POSTERN_DEV=1 go run ./cmd/hub --data-dir ../data
# Terminal 3: the web app with hot reload (proxies /api to :8080, keeps Host so CSRF passes)
pnpm --filter @postern/web dev
```

Local test credentials (development only, never for a real Hub): devmail
accounts `you@work.test`, `you@personal.test`, `you@side.test` use password
`devpass`; the local dev Hub admin used during integration is
`alex@ellis.test` / `devhub-admin-2026`. `.claude/launch.json` has `devmail`,
`hub` (runs `hub/bin/postern-hub` with data in `./data/dev`) and `web-dev` configs.

Production web build: `pnpm build:web` then `scripts/build-hub.sh` copies
`apps/web/dist` into `hub/internal/webui/dist` (embedded with `go:embed`).
