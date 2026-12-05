# Rules phase C: handover

Phase C adds the remaining rule steps `reply`, `webhook` and `notifyMessage`, the alerts (stored,
deduplicated, dismissable, delivered to ntfy, Discord and Gotify), the outbound SSRF guard, and
`postern-hub import-mailmanager`. Plan: [RULES-PLAN.md](../RULES-PLAN.md). Earlier phases:
[PHASE-A.md](PHASE-A.md), [PHASE-B.md](PHASE-B.md). User docs: [docs/rules.md](../../rules.md).

The owner's priorities:

1. **Speed.** Every runner only inserts one row (`rule_outbound` for a reply, `rule_jobs` for a
   webhook or notification) and kicks a worker. The new-mail path never does HTTP, never reads a
   body and never waits for a send.
2. **Nothing lost, nothing sent twice.** Replies use the phase B queue (in-doubt check against Sent,
   same Message-ID on resend). Jobs are keyed by the step's run key (`UNIQUE(user_id, run_key)`,
   `INSERT OR IGNORE`), so a re-run of the same evaluation never adds a second job. Webhooks are
   at-least-once: a crash between the POST and recording it repeats the POST with the same
   `X-Postern-Delivery` / `deliveryId`.
3. **Self-healing.** At start `runJobsLoop` turns `running` jobs back into `waiting`; the reply rows
   resume from their stage like every other `rule_outbound` row.

## Where things are

| What | File |
|---|---|
| Reply step: guards, enqueue, full-header check, building | `hub/internal/mail/automation/autoreply.go` |
| Job worker (webhook, notify, channel delivery), payloads | `hub/internal/mail/automation/jobs.go` |
| Guarded HTTP client and URL checks | `hub/internal/mail/automation/hookclient.go` |
| Alerts: record/dedupe, channels, delivery, endpoints | `hub/internal/mail/automation/alerts.go` |
| MailManager import (conversion, report) | `hub/internal/mail/automation/mmimport.go` |
| CLI wiring (`import-mailmanager`) | `hub/internal/app/mmimport.go`, `hub/cmd/hub/main.go` |
| Reply in the queue (kind, stages, EML, restore) | `rulemail.go`, `rulemail_build.go`, `rulemail_api.go` |
| `insertRule` (shared by create and the importer) | `hub/internal/mail/automation/rules.go` |
| Migration | `hub/internal/store/migrations/2540_rules_alerts_jobs.sql` |
| Setting `POSTERN_RULES_ALLOW_LAN` | `hub/internal/config/config.go`, `docs/configuration.md` |
| Protocol (comments, `RuleWebhookPayload`) | `packages/protocol/src/index.ts` |
| End-to-end tests | `hub/internal/mail/rulejobs_test.go` (+ `testdata/mailmanager_schema.sql`) |
| Unit tests (guard, no-reply addresses) | `hub/internal/mail/automation/hookclient_test.go` |

`stubs.go` is gone: the alert routes are real now and `notImplemented` moved into `custody.go`.
`automation.New` sets `RaiseAlert = RecordAlert`, the hook policy, and registers the job steps.
`Run` runs the rule mail loop and the job loop side by side. Deleting a user deletes
`rule_jobs`, `rule_alerts` and `rule_alert_channels`. `mail.Service.Automation()` exposes the
automation service for the importer.

## Automatic reply

```
reply: pending → queued → sent → done        (kind = 'reply', no custody, no source removal)
```

- **Runner** (`enqueueReply`): target is the first Reply-To, else From. Refused (outcome `skipped`,
  with the reason in the activity) when the message carries this Hub's `X-Postern-Id`, is outgoing,
  has no sender, is automated (`rulematch.IsAutomated`, any `List-*`, `X-Auto-Response-Suppress`
  all/oof/autoreply), the target or From is a no-reply address (`noReplyLocal`), or the target is
  the mailbox itself. Inside one write transaction: an existing row for the run key is reused; a
  reply of the same mailbox to the same recipient in the last 24 h (status not
  failed/skipped/restored) makes this one `skipped` ("Already replied to … in the last 24 hours");
  else the row is inserted at `pending`. Durable because it is counted from `rule_outbound`
  (index `rule_outbound_reply`).
- **Fast lane** (`stageReplyCheck`): the stored headers lack `X-Postern-Id` and `Return-Path`
  (REVIEW-B #7), so the worker reads the source once and checks the full header block
  (`replyCheck`: our id, `Return-Path: <>`, automated, `multipart/report`). Refused → `skipped`.
  Source gone → proceeds (the stored headers passed). Other errors → normal `fail()` retries.
  Then `queued`.
- **Send lane**: unchanged phase B code: limits and breaker count replies, in-doubt handling, Sent
  copy removed in cleanup unless `keepSentCopy`.
- **Message** (`buildReply`): text/plain, `Re:` subject, In-Reply-To, References (capped),
  `Auto-Submitted: auto-replied`, `X-Auto-Response-Suppress: All`, `X-Postern-Id`, `X-Postern-Rule`.
- **Queue page**: replies are listed and counted; EML download works without custody; Restore
  before sending cancels ("no automatic reply was sent"), after sending answers 409.

## Jobs (`rule_jobs`)

`kind` is `webhook`, `notify` or `channel`; `status` `waiting → running → done | failed`. The id is
derived from the run key, so job, activity and `deliveryId` line up. 4 workers, 10 s timeout per
attempt, retries 1m, 5m, 30m, 2h, 6h, then `failed`. Woken by kicks and the 15 s tick; at start
`running` → `waiting`. Done and failed jobs are deleted after 30 days (hourly).

- **webhook**: POST of `WebhookPayload` (`event: "rule.matched"`, deliveryId, rule id and name,
  mailbox id and address, sender, sender name, subject, Message-ID, receivedAt; never the body),
  headers `X-Postern-Event`, `X-Postern-Delivery`. 2xx = done. 4xx other than 408/429 and a blocked
  address are permanent. A failed webhook updates its activity row to `failed` and raises
  `rule_failed`. The activity row of the step can be committed after the job runs (REVIEW-B #11):
  `noteJobActivity` retries for ~5 s in a tracked goroutine.
- **notify**: `core.Notify` (NotifyMail, title = the step's message, else the sender) through the
  existing push path, in addition to the normal new-mail notification. With `alertChannels: true`
  it also queues channel jobs (`notify:<jobid>:<channel>`).
- **channel**: one delivery to one alert channel (below).

Test mode never calls runners (phase A), so nothing is queued for test rules.

## Outbound guard (`hookclient.go`)

`checkHookURL` before each request: http(s) only, a host, no userinfo; `localhost`/`*.localhost`
always refused; `.local`, `.internal`, `.lan`, `.home.arpa` and single-label names only with LAN
allowed; IP literals checked against the policy. The client checks **every dialled address** in
the dialer's `Control` hook, so redirects (max 3, http(s)) and DNS rebinding are covered; no proxy
from the environment. Policy: public unicast only; with `POSTERN_RULES_ALLOW_LAN` also RFC 1918,
CGNAT 100.64/10, ULA fc00::/7 (also as IPv4-mapped). Loopback, link-local (cloud metadata),
unspecified and multicast are never allowed. `SetHookPolicy(allowLAN, allowAll)`: `allowAll` is set
only in dev mode and tests (httptest listens on loopback).

## Alerts

- `RecordAlert(ctx, user, kind, details)` is `RaiseAlert`, so phase B's paused/failed/bounced/sign-in
  alerts and `rule_failed` all land here. Dedupe key: sign-in → kind+mailbox; breaker pause →
  kind+mailbox+breaker; otherwise kind+mailbox+rule. A partial unique index allows one open
  (undismissed) alert per key; a repeat increments `count` and `last_at` and sends nothing. A new
  alert queues one channel job per ready channel in the same transaction (`alert:<id>:<channel>`)
  and sends one `NotifySystem` push.
- Channels: ntfy (server default https://ntfy.sh, topic `[A-Za-z0-9_-]{1,64}`, optional token),
  Discord (webhook URL, must be discord(app).com/api/webhooks except in dev), Gotify (server, app
  token). Secrets are sealed with the vault (AAD `alert-channel:<user>:<kind>`) and write-only: GET
  returns `hasToken`/`hasWebhook`; on PUT an absent field keeps, `""` clears. Server URLs go
  through `checkHookURL`.
- Endpoints: `GET /api/v1/alerts` (open first, newest, max 200, repeats as " (N times)"),
  `POST /api/v1/alerts/{id}/dismiss` (idempotent 204; 404 for others' alerts),
  `GET|PUT /api/v1/alerts/channels`, `POST /api/v1/alerts/channels/test` → `{ok, error}`
  (synchronous, through the guard).
- Dismissed alerts are deleted after 30 days.

## MailManager import

`postern-hub import-mailmanager <mailmanager.db> [--user <email>] [--dry-run]`. Opens the file
read-only (`mode=ro`, `query_only`), needs the Hub stopped (`app.Build` takes the data-dir lock; the
error says so). Mailboxes are matched by address. Per rule:

- run_script → skipped; account rule of an unmapped mailbox → skipped; a global rule applies to all
  mapped mailboxes (unmapped ones noted), split into one rule per mailbox if it moves or copies;
- no conditions → `header From exists`; mode always `test` (noted when it was live);
- actions → steps (redirect, forward, reply, capture, delete, mark unread, unflag, copy,
  notify → `notifyMessage {alertChannels: true}`, webhook) or legacy fields (mark read, flag,
  move); folders by remote id, path or name; unknown folder → skipped;
- `validateRule` failures (e.g. RE2 cannot parse a look-ahead) → skipped with the message;
- rule ids are deterministic (sha256 of user, MailManager id and mailbox), so a second run reports
  `exists` and changes nothing. `--dry-run` writes nothing.

Captured mail, alert channels, activity and users are not imported (MailManager's captured mail is
sealed with its own key); the report says so.

## Index check

`messages(user_id, received_at)`: with 200k rows, the "newest N" query used by test-against-recent
took 84 ms (temp B-tree sort) without an index and 60 µs with
`mail_messages_received(user_id, received_at, n)`. Added in 2540.

## Tests

`hub/internal/mail/rulejobs_test.go` (devmail IMAP/SMTP, httptest):

| Test | Covers |
|---|---|
| `TestRuleAutoReply` | reply sent, headers (Auto-Submitted, In-Reply-To, References, X-Postern-Id), Sent copy removed, activity |
| `TestRuleAutoReplyGuards` | 8 refusals: our id, automated, list, no-reply, X-Auto-Response-Suppress, delivery report, self, outgoing |
| `TestRuleAutoReplyLimit` | once per sender per mailbox per 24 h, other sender still gets one |
| `TestRuleAutoReplyRestart` | restart at pending, queued, send_started, sent-but-not-recorded: exactly one reply |
| `TestRuleWebhook` | payload, retry after 503, 404 → failed + `rule_failed` alert + activity |
| `TestRuleWebhookGuard` | strict policy refuses loopback, job fails permanently |
| `TestRuleWebhookRestart` | worker stops after marking the job running (hook) → reset at start, delivered exactly once |
| `TestRuleNotify` | push notification with the message, ntfy delivery, a re-run does not notify twice |
| `TestAlertChannels` | write-only secrets, validation, keep/clear, Send test for ntfy, Discord, Gotify |
| `TestAlertsDedupeAndDismiss` | one alert per condition, count, dismiss, new alert after dismiss |
| `TestAlertFromRuleMail` | a phase B alert (redirect needs attention after all retries) is stored |
| `TestImportMailManager` | fixture built from MailManager migrations 1-3: mapping, steps, splits, skips, dry run, idempotent |

`hookclient_test.go`: address policy, URL checks, redirects to 169.254.169.254 and [::1] blocked,
no-reply addresses.

## Deviations from the plan

- Webhooks, notifications and channel deliveries use a new `rule_jobs` table, not `rule_outbound`:
  they have no stages, custody or send limits, and keeping them out leaves the Queue page about mail.
- A reply has no custody copy; its fast-lane stage is a header check (`pending → queued`).
- "Once per day" is a rolling 24 hours per sender and mailbox.
- `notifyMessage` comes in addition to the normal new-mail notification.
- A new alert also sends one device notification (`NotifySystem`); repeats are only counted and
  shown as " (N times)" in the message.
- The LAN switch is the environment variable `POSTERN_RULES_ALLOW_LAN`, not a UI setting.
- Protocol: comment updates and `RuleWebhookPayload` only; no changes in apps/web or packages/core.

## Known gaps / not verified

- Only devmail (IMAP/SMTP) was exercised; Gmail, Microsoft Graph and JMAP replies were not run.
- Real ntfy, Discord and Gotify servers were not contacted (httptest stand-ins with their formats).
- Webhooks are at-least-once by design (see above).
- The importer needs the Hub stopped.
- REVIEW-B.md findings other than #7 and #11 are not addressed here.
