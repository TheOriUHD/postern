# Plan: MailManager's rules inside Postern

Status: plan only, nothing built. Written 2026-12-05.

MailManager is a separate self-hosted server (Node, Fastify, its own web panel) that watches Outlook.com and
Gmail mailboxes over IMAP and runs rules the moment mail arrives. Its core is the **redirect**: take a matching
message out of the inbox within seconds, resend it elsewhere with a `[REDIR]` prefix, and never lose it on the
way. This plan folds that into the Postern Hub so MailManager can be retired.

Source read for this plan: the `mailmanager.bundle` git bundle (20 commits, 176 files): `README.md`,
`packages/shared/src/rules.ts`, `apps/server/src/engine/*`, `apps/server/src/queue/outbound.ts`,
`apps/server/src/mail/custody.ts`, the migrations. Not every file was read and its tests were not run.

## 1. What each side has today

| | MailManager | Postern |
|---|---|---|
| Where rules run | One server, on new mail (IMAP IDLE, 30 s poll) | The Hub on new mail (`automation.OnNewMessages`); devices run the harmless ones while the Hub is away |
| Conditions | Structured list: address (from/to/cc/reply-to/any recipient; contains, equals, domain, regex), text (subject, body, attachment name), any header, has attachments, size, weekday and time window, is a reply, is automated; **exceptions**; all/any | One search query (`from:`, `subject:`, `has:`, `larger:` …), optional mailbox list |
| Actions | redirect, forward (inline / as attachment), auto-reply, move, copy, delete (Trash or permanent with a restorable copy), capture, mark read/unread, flag/unflag, notify, webhook, run script | archive, mark read, flag, trash, spam, add tags, move to folder, category, notify always/never |
| Test mode | Per rule (Enforce / Test); "test against the last 50 messages"; simulated entries in the activity log | "Test" on a sample of 20; "Apply to existing mail" |
| Sending safety | Per-rule and per-mailbox daily caps (100 / 200), circuit breaker (20 a minute pauses 15 minutes), loop guard (no redirect to the mailbox's own address, `X-MailManager-Id` header, no auto-reply to automated mail), bounce matching | None (rules do not send) |
| Durability | Custody store (AES-256-GCM copies, verified before anything is removed), staged outbound rows (`custody_saved → source_removed → queued → sent → done`), reconciler at start, retry queue (1 m, 5 m, 30 m, 2 h, 6 h) with Retry / Change recipient / Restore to mailbox / Download .eml | Encrypted message blobs, compose outbox with retries, sent log |
| Providers | Outlook.com and Gmail, IMAP + SMTP only | Gmail API, Microsoft Graph, IMAP, JMAP |
| Other | Activity log with undo, alerts (ntfy, Discord, Gotify), users with roles and TOTP, JavaScript scripts in a sandbox | Tags, categories, screener, multi-device sync, push notifications |

## 2. Design decisions

1. **The Hub is the only executor of anything that sends or removes for good.** Redirect, forward, auto-reply,
   capture, permanent delete, webhook and script run on the Hub only. Devices keep running today's local
   actions while the Hub is unreachable and skip the rest (the Hub runs them when it is back, for mail still
   in the inbox). Two devices must never each send a copy.
2. **Rewrite in Go, do not port code.** The Hub is Go; MailManager is TypeScript. The schema, the stage machine
   and the test cases carry over; the code does not.
3. **Keep Postern's query rules and add structured conditions next to them.** A rule has `query` (as today),
   `conditions` and `exceptions` (new, MailManager's schema) and `match: all | any`. A rule matches when the
   query matches (if set) and the condition list matches and no exception does. The web editor shows the
   structured builder by default and the query as "advanced".
4. **Rules act through the provider adapters, not raw IMAP.** Removal uses each adapter's own delete or move
   (Gmail API trash + delete, Graph delete, IMAP expunge, JMAP destroy). MailManager's Gmail lesson (a plain
   expunge only archives) is covered by the Gmail API path, and must be tested there and for Gmail over IMAP.
5. **Sent mail keeps the mailbox as sender.** Redirect: `From` = the mailbox, `Reply-To` = the original sender,
   body bytes unchanged, subject prefix. This is MailManager's behaviour and what providers accept.
6. **New rules that send start in Test mode**, as in MailManager.

## 3. What gets built

### 3.1 Conditions (no risk: nothing is sent)

- Protocol: `Rule.conditions`, `Rule.exceptions`, `Rule.match`, with MailManager's condition kinds
  (`address`, `text`, `header`, `has_attachments`, `size`, `received_time`, `is_reply`, `is_automated`).
- Hub: a matcher over the stored message row plus headers; `body` and `attachment_name` need the body, so a
  rule that uses them makes the Hub fetch the body before matching (it already does for recent mail).
- `received_time` uses the account's time zone setting (new, default: the Hub's).
- Regex: Go's RE2 (no catastrophic backtracking); validated when the rule is saved.
- Devices: the same matcher (shared Go code), so offline rule runs agree with the Hub.

### 3.2 Test mode and activity log

- `Rule.mode: "live" | "test"`. In test mode the executor records what it would have done.
- Activity log: table `rule_activity` (rule, message, action, outcome `done | simulated | skipped | failed`,
  detail, undo data). Page "Activity" in Settings → Rules, with filters and **Undo** where an action is
  reversible (move, mark, flag, tag, capture, delete with a copy).
- "Test against recent mail": the existing test endpoint, extended to the last 50 messages and the new
  conditions, listing which messages match and which actions would run.

### 3.3 Custody store

- Table `mail_custody` (id, mailbox, kind `redirect_source | capture | deleted | outgoing`, blob path, sha256,
  size, original folder and flags, Message-ID, subject, sender, received time, rule, created, expires,
  restored). Blobs go through the Hub's existing encrypted blob store, fsynced and read back (hash check)
  before the caller may remove anything from the mailbox.
- Page "Captured": read, download `.eml`, put back into the mailbox (append with original flags and date),
  delete. Retention setting; captures are kept until deleted.
- Backups already include the blob directory and the vault key.

### 3.4 Outbound queue for rule mail

- Table `rule_outbound` with MailManager's stages: `custody_saved → source_removed → queued → sent → done`,
  status, attempts, next attempt, recipients, rule, custody ids, error class.
- A reconciler at Hub start resumes every row from its stage.
- Sending goes through the provider adapter's `Send` (as compose does). Retries: 1 m, 5 m, 30 m, 2 h, 6 h,
  then the row waits for the user: Retry, Change recipient, Restore to mailbox, Download `.eml`.
- Redirects remove the provider's automatic Sent copy afterwards (best effort, as in MailManager).
- A failed send never puts the message back in the inbox by itself.
- Page "Queue" next to "Captured"; a count in the sidebar when something is waiting.

### 3.5 Sending actions and their guards

- Actions: `redirect {to[], subjectPrefix}`, `forward {to[], comment, asAttachment, keepSentCopy}`,
  `reply {text, keepSentCopy}`. At most one terminal action per rule (redirect, capture, move, delete).
- Limits (Settings → Rules → Limits): per rule per day (default 100), per mailbox per day (default 200),
  circuit breaker (more than 20 sends a minute pauses that mailbox's rule sending for 15 minutes). Hitting
  one raises an alert and leaves mail in the queue, never in limbo.
- Loop guard: a rule may not target one of the user's own mailbox addresses that would match it again; every
  rule mail carries `X-Postern-Id` and `X-Postern-Rule`; mail carrying this Hub's `X-Postern-Id` is never
  processed by sending rules; auto-replies carry `Auto-Submitted: auto-replied` and are not sent to automated
  mail, mailing lists or `no-reply` addresses, and at most once per sender per day.
- Bounces of rule mail are matched by `X-Postern-Id` / Message-ID, taken out of the inbox, attached to the
  queue row and shown there.

### 3.6 Other actions

- `capture`, `copy {folder}`, `delete {permanent}` (permanent keeps a custody copy for the retention period),
  `mark_unread`, `unflag`.
- `webhook {url}`: POST with a small JSON document (rule, mailbox, sender, subject, Message-ID; no body by
  default). Goes through the Hub's outbound guard (no internal addresses unless the admin allows LAN targets).
- `notify {message}`: a Postern notification on the user's devices, and optionally the alert channels below.

### 3.7 Alerts

- Channels: ntfy, Discord webhook, Gotify (Settings → Notifications → Alerts), with "Send test".
- Raised for: sending paused (limit or breaker), a queue item that ran out of retries, a mailbox that needs
  sign-in while rule mail is waiting. Also shown in the web app.

### 3.8 Scripts (last, optional)

- MailManager runs user JavaScript `onMessage(msg, mail)` in a worker with `node:vm`. The Hub is one Go
  binary; options are an embedded JS interpreter (goja) with a time and memory limit and no I/O beyond the
  script API, or dropping scripts in favour of webhooks. Decide after 3.1–3.7 are in use.

### 3.9 Import and retirement

- `postern-hub import-mailmanager <mailmanager.db>`: reads the rules (and optionally the captured mail with
  its key file), maps accounts to Postern mailboxes by address, creates the rules in **Test** mode.
- Run both side by side for a few days with Postern's rules in Test mode, compare the activity logs, then
  switch Postern to Enforce and stop MailManager. Never have both enforcing the same redirect.

## 4. Order of work

| Step | Content | Risk |
|---|---|---|
| 1 | Conditions, exceptions, all/any; matcher shared with devices; web rule builder | Low |
| 2 | Test mode, activity log, undo, "test against the last 50" | Low |
| 3 | Custody store, Captured page, `capture` / `copy` / permanent delete | Medium: removes mail |
| 4 | Outbound queue, redirect and forward, limits, breaker, loop guard, bounces, Queue page | High: sends mail |
| 5 | Auto-reply, webhook, notify, alert channels | Medium |
| 6 | Import command, parallel run, retire MailManager | Medium |
| 7 | Scripts (or decide against) | — |

Each step ships on its own. Steps 3 and 4 need tests against the local test mail server for every stage,
including a kill between each pair of stages, before they run on a real mailbox.

## 5. Open questions for the owner

1. Scripts: are any in use today, and for what? (Decides 3.8.)
2. Should a redirect also be possible **to** a Postern mailbox of another user on the same Hub without SMTP?
3. Retention of custody copies for redirects after a successful send (MailManager: a settings value).
4. Roles: MailManager has admin / operator / viewer. Postern has admin and members; rules are per user.
   Is a shared "operator" view of the queue needed?
5. The phone and desktop apps: read-only views of Activity, Queue and Captured, or web only at first?
