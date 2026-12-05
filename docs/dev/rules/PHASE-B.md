# Rules phase B: handover

Phase B adds the rule steps that keep, remove, copy and send mail: `capture`, `copy {folderId}`,
`delete {permanent: true}`, `redirect` and `forward`, with the custody store, the staged outbound
queue, guards (limits, breaker, loop guard), bounce matching and the Captured and Queue endpoints.
Plan: [RULES-PLAN.md](../RULES-PLAN.md) §3.3-3.6. Phase A: [PHASE-A.md](PHASE-A.md).

The owner's three priorities and how they are met:

1. **Speed.** A step runner only inserts one `rule_outbound` row and kicks the worker; the new-mail
   path never reads a body, talks to a provider or waits for a send. A fast lane (4 workers) takes
   each row through custody and removal; sending runs on a separate per-mailbox lane. In the timing
   test the source leaves the inbox ~30 ms after the sync step while the send hangs at SMTP.
2. **Never lose a message.** Before a source is removed, the whole message is sealed, fsynced and
   read back, and its sha256 is checked (`saveCustody`). The removal is queued in mail-core's action
   pipeline in the same transaction that moves the row to `source_removed`. A failed send never puts
   mail back by itself and never drops it either: the row waits for the user.
3. **Self-healing.** Every transition is one conditional, durable `UPDATE ... WHERE stage = ?`. The
   reconciler (at start, then every 15 s and on every kick) resumes each unfinished row from its
   stage. A send that a crash interrupted is "in doubt": it is checked against the synced mail and
   only sent again (with the same Message-ID) after a 2-minute grace period.

## Where things are

| What | File |
|---|---|
| Worker, stages, guards, runners | `hub/internal/mail/automation/rulemail.go` |
| Building redirect and forward messages | `hub/internal/mail/automation/rulemail_build.go` |
| Queue endpoints, restore and undo | `hub/internal/mail/automation/rulemail_api.go` |
| Custody store and Captured endpoints | `hub/internal/mail/automation/custody.go` |
| Bounce detection and matching | `hub/internal/mail/automation/bounce.go` |
| What automation needs from mail-core (`mailapi.RuleMail`) | `hub/internal/mail/mailapi/rulemail.go` |
| Its mail-core implementation | `hub/internal/mail/rulemail.go` |
| `provider.Importer` (store a raw message with flags and date) | `hub/internal/provider/provider.go` |
| Importers | `providers/imap/send.go` (APPEND), `providers/gmail/import.go` (messages.import), `providers/jmap/import.go` (upload + Email/import), `providers/microsoft/import.go` (MIME create + PATCH) |
| Extra headers in built messages | `compose/mimebuild` `Message.Headers` |
| Migration | `hub/internal/store/migrations/2530_rules_custody_outbound.sql` |
| End-to-end tests (devmail, real IMAP/SMTP adapter) | `hub/internal/mail/rulemail_test.go` |

`automation.New` now registers the five runners, sets `RestoreCustody` to `restoreCustodyHook` and
sets `RaiseAlert` to a no-op. `Service.Run` starts the rule mail loop next to the pending loop.

## Stages

```
redirect:                pending → custody_saved → source_removed → queued → sent → done
forward:                 pending → custody_saved → queued → sent → done
capture, delete{perm.}:  pending → custody_saved → source_removed → done
copy:                    pending → done
```

| Stage | What happened | Who moves it on |
|---|---|---|
| `pending` | The runner inserted the row (new-mail path) | fast lane: `stageCustody` reads the source (stored `.eml` if complete, else the second connection), runs the loop guard on the full headers, saves custody (or performs the copy) |
| `custody_saved` | Verified copy exists | fast lane: `stageRemove`. Waits (rescheduled, sibling jobs wake it) while another job of the same message is still `pending`, so copy/forward read the message before a redirect removes it. Then `RemoveMessages` queues the provider delete and the stage change in one transaction |
| `source_removed` | Removal queued in `mail_ops` (the pipeline retries it; `ErrGone` counts as done) | fast lane: redirect → `queued`, capture/delete → `done` |
| `queued` | Waiting to send | send lane: in-doubt check, guards, build, `send_started_at` persisted, provider `Send` |
| `sent` | Provider accepted | send lane: removes the Sent copy (redirect; forward with `keepSentCopy: false`) |
| `done` | Finished (`status` says how) | `cleanupRuleMail` deletes rows after 30 days |

Statuses: the protocol ones (`waiting`, `sending`, `paused`, `needs_attention`, `sent`, `restored`)
plus internal `done` (capture/delete/copy finished), `failed` (source gone before the rule acted)
and `skipped` (loop guard). The API maps `pending` → `custody_saved`, `done` → `sent`,
`failed`/`skipped` → `needs_attention`, and the Queue list hides non-sending kinds and
failed/skipped rows (those are in the activity log).

Retries for any stage: 1 m, 5 m, 30 m, 2 h, 6 h (or longer if the provider says Retry-After), then
`needs_attention` and an alert. Auth errors and permanent refusals go to `needs_attention` at once.

Ids are derived from the step key (`jobIDs`: `rob_…`, `cus_…`), so a re-run of the same evaluation
finds the same row (`INSERT OR IGNORE`). Rule mail gets `Message-ID: <rowid>.<hubtag>[.rN]@<mailbox
domain>`; `.rN` after a change of recipients or a resend after a bounce. The hub tag is random, kept
in kv `rules:hub_tag`.

## Tables (migration 2530)

| Table | Purpose |
|---|---|
| `mail_custody` | Kept copies. Kind `redirect_source`, `capture`, `deleted` or `outgoing` (the original a forward is built from). Blob path `custody/<user>/<last 2 chars of id>/<id>.eml` under the blob dir, sealed with the user's vault key (AAD `rule-custody:<id>`), sha256 of the plain bytes, original folder, flags, received time, rule, outbound id, `restored_at` |
| `rule_outbound` | One row per rule job (all five kinds). `run_key` unique per user (the StepContext key), stage, status, recipients, subject, custody id, out Message-ID, attempts, `next_attempt_at`, `send_started_at` (in-doubt marker), `sent_at` (limits count this), `sent_ref` (JSON: provider ref of the Sent copy, whether the provider saves sent mail itself), error class and text, bounce time and reason |
| `rule_send_pause` | Circuit breaker pause per mailbox (`until`, reason) |
| `rule_bounce_checks` | New mail that looks like a bounce, to be read and matched in the background |

Retention: `capture` is kept until deleted. The other kinds expire `custodyRetentionDays` after
creation (computed when listed, so a settings change applies at once) and are pruned hourly, never
while an unfinished row needs them. User deletion removes all four tables' rows and the
`custody/<user>` directory.

## Endpoints

All `api.Authed`, on the Hub; the device (client mode) proxies them to the Hub (`clientmode`'s route
table already sent `/rules/**` except `test` and `{id}/apply`; asserted in `TestProxyRouteTable`).

| Route | Result |
|---|---|
| `GET /api/v1/rules/captured?kind=&mailboxId=&cursor=&limit=` | `{items: RuleCustodyItem[], nextCursor?}`, newest first. Default hides `outgoing` |
| `GET /api/v1/rules/captured/{id}` | `RuleCustodyDetail` (parsed, HTML sanitized) |
| `GET /api/v1/rules/captured/{id}/eml` | The original bytes (`message/rfc822`, attachment) |
| `POST /api/v1/rules/captured/{id}/restore` | `RuleCustodyItem`. Back into the original folder (inbox fallback) with flags and received date; idempotent (`restored_at` claimed first, released on failure). If an outbound row uses the copy, restore goes through that row (a redirect not yet sent is then never sent) |
| `DELETE /api/v1/rules/captured/{id}` | 204; 409 while an unfinished rule mail needs the copy |
| `GET /api/v1/rules/queue?status=&cursor=&limit=` | `RuleOutboundList` (redirect/forward only, `attention` count) |
| `GET /api/v1/rules/queue/{id}/eml` | The message as it is (or would be) sent |
| `POST /api/v1/rules/queue/{id}/retry` | `RuleOutboundItem`. Due now with fresh retries; a bounced item is sent again with a new Message-ID; 409 when already sent or restored. Guards still apply |
| `POST /api/v1/rules/queue/{id}/recipients {to}` | `RuleOutboundItem`. Validated like a step's `to`; the mailbox's own address is refused; new Message-ID |
| `POST /api/v1/rules/queue/{id}/restore` | `RuleOutboundItem` with status `restored`. Not removed yet → cancelled (custody dropped); removed → custody imported back; a sent forward → 409 |
| `POST /api/v1/rules/activity/{id}/undo` | Phase A route; now handles `RuleUndo.OutboundID` (redirect, capture, permanent delete) through the same restore |

The queue actions take an in-memory claim on the row (wait up to 5 s, else 409), so they never race
the worker. The protocol was not changed, except one comment in `packages/protocol` (copy is
Hub-only).

## Guards (RULES-PLAN §3.5)

- **Limits** (`RuleSettings.limits`): per rule and per mailbox, a rolling 24 h counted from
  `rule_outbound.sent_at`. A row over the limit is `paused` (class `limit`) until the oldest counted
  send is 24 h old. It stays visible in the Queue (its source is already in custody for a redirect),
  never in limbo. Alert `sending_paused` on the first pause for that reason.
- **Circuit breaker**: more than `breakerPerMinute` (20) sends from a mailbox in 60 s writes
  `rule_send_pause` for `breakerPauseMinutes` (15); every row of that mailbox is `paused` (class
  `breaker`) until then; alert `sending_paused`.
- **Loop guard**, three layers: (1) at save, a redirect/forward to an address of a mailbox in the
  rule's scope is a 400 `steps.N.to: …` (`checkOwnTargets`; all mailboxes when the scope is empty);
  (2) the runner refuses a target equal to the message's own mailbox address, and skips mail whose
  stored `X-Postern-Id` carries this Hub's tag; (3) the worker checks `X-Postern-Id` again on the full
  source before anything is kept or sent. Skips are recorded in the activity log.
- Every rule mail carries `X-Postern-Id: <hubtag>/<rowid>`, `X-Postern-Rule: <ruleid>` and
  `Auto-Submitted: auto-forwarded`; a redirect also `X-Postern-Original-Message-Id`.
- **Bounces**: while the user sent rule mail in the last 14 days, new mail that looks like a DSN
  (mailer-daemon/postmaster, typical subjects, `multipart/report`) gets a `rule_bounce_checks` row
  on the new-mail path (no body read there). The worker reads it, matches by this Hub's
  `X-Postern-Id`, else by the rule mail's Message-ID, stores time and reason (Diagnostic-Code or
  Status) on the row, sets it `needs_attention` (class `rejected`), raises
  `queue_needs_attention` and moves the bounce to Trash.

## Redirect and forward

- **Redirect**: From = the mailbox's default identity (else its address), Reply-To = the original
  Reply-To or From, To = the targets, Subject = prefix + subject (default `[REDIR]`, `""` = none,
  not doubled). The original header block is copied minus envelope/trace/authentication fields
  (`redirectDrop`), and the body bytes are unchanged.
- **Forward**: a new message (`mimebuild`) with the comment, then the original inline (text, HTML,
  attachments) or attached as `message/rfc822`. An attached message is now sent 7bit/8bit as RFC 2046
  requires (base64 only for data that can't travel as lines); this changed `mimebuild` for compose
  attachments of type `message/rfc822` too.
- Sending goes through `Core.WithAdapter` + `Adapter.Send` like compose. Where the provider does not
  file sent mail itself (IMAP), every rule mail is appended to Sent: it is how an interrupted send is
  recognised after a restart. The `sent` stage then removes the Sent copy for redirects and for
  forwards with `keepSentCopy: false`: by the ref the adapter returned, else by Message-ID in the
  synced mail; on providers that file it themselves it waits up to 10 minutes for the copy to sync
  (best effort, as in MailManager).
- Removal uses `provider.OpDelete` through mail-core's pipeline, i.e. each adapter's own permanent
  delete (Gmail batchDelete, IMAP expunge, Graph delete, JMAP destroy).

## Hooks for phase C and later

- `Service.RaiseAlert func(ctx, userID, kind string, detail AlertDetail)`, no-op by default. Kinds
  used: `sending_paused`, `queue_needs_attention`, `mailbox_needs_signin` (exported constants
  `Alert*`). `AlertDetail{Message, MailboxID, RuleID, OutboundID}`. Phase C connects the channels.
- `Service.RestoreCustody` is installed (`restoreCustodyHook`).
- Test hooks: `SetRuleMailHooks(RuleMailHooks{BeforeStage, AfterStage, BeforeSend, AfterSend})`,
  `SetNow`, `DrainRuleMail` (synchronous worker), `ReconcileRuleMail`, `CleanupRuleMail`.
- Auto-reply (`reply`) can reuse the whole pipeline: add a kind, a builder in `rulemail_build.go`
  and register the runner; the limits, breaker, loop guard, in-doubt handling and Queue apply as
  they are. Webhooks and notify-to-channel are not rule mail and need their own runners.
- `mailapi.RuleMail` (type-asserted from `Core`): `MessageSource`, `RemoveMessages(…, then func(tx))`,
  `ImportMessage`, `CopyMessage`, `MessagesByHeader`. A Core without it (test fakes) makes the
  runners record "Not available yet".

## Tests

`hub/internal/mail/rulemail_test.go` runs the real automation service against devmail (IMAP + SMTP,
the real IMAP adapter):

| Test | Covers |
|---|---|
| `TestRuleMailRedirect` | Every stage; headers; body bytes unchanged; Sent copy removed; Queue item; custody `.eml` equals the original; activity undoable; no re-run on later syncs |
| `TestRuleMailForward` | Inline with comment, keepSentCopy default; as attachment (7bit `message/rfc822`) without Sent copy; source stays |
| `TestRuleMailCaptureAndRestore` | Captured list/detail/.eml; restore with flags and date, idempotent; restored mail is not captured again; delete |
| `TestRuleMailDeletePermanentAndUndo` | Not in Trash; custody kind `deleted`; activity undo puts it back byte for byte |
| `TestRuleMailCopy`, `TestRuleMailCopyThenRedirect` | Copy (APPEND); copy reads the message before a redirect of the same rule removes it |
| `TestRuleMailCrashBetweenStages` | A kill after `pending`, `custody_saved`, `source_removed`, `queued`, before the Send, after the Send but before it was recorded, and after `sent`; then a restart: exactly one copy delivered, source not in the inbox, kept original intact, Sent folder clean. In-doubt sends are not resent before the grace period |
| `TestRuleMailRemovalDoesNotWaitForSend` | Full `automation.Run`; the SMTP delivery blocks; the source leaves the inbox while the send is in flight |
| `TestRuleMailPerRuleLimit`, `TestRuleMailPerMailboxLimit`, `TestRuleMailCircuitBreaker` | Pause, alert, visible in Queue, resumes by itself |
| `TestRuleMailLoopGuard` | Save-time 400; mail with this Hub's `X-Postern-Id` is skipped and stays |
| `TestRuleMailRetryAndChangeRecipient` | SMTP down: 6 attempts, then needs_attention + alert; never put back by itself; queue `.eml`; recipients change (own address refused) sends with `.r1`; retry of a sent item 409 |
| `TestRuleMailRestoreFromQueue`, `TestRuleMailUndoRedirectBeforeSend`, `TestRuleMailUndoBeforeRemoval` | Restore and undo at each point; nothing sent afterwards |
| `TestRuleMailBounce` | DSN matched by X-Postern-Id, reason recorded, bounce moved to Trash, alert, retry resends with a new Message-ID |
| `TestRuleMailCustodyRetention` | Redirect sources expire, captures stay |

## Deviations from the plan

- **One table for all rule jobs.** `rule_outbound` also carries capture, permanent delete and copy
  jobs (hidden from the Queue), so they get the same durable stages, reconciler and undo. An extra
  internal stage `pending` (before custody) is mapped to `custody_saved` in the API, and internal
  statuses `done`/`failed`/`skipped` are mapped too, so the protocol is unchanged.
- **No early local hide.** The source disappears when the provider delete is queued (moments later,
  in the fast lane), not on the new-mail path itself, so a crash can never hide a message that was
  not kept.
- **`copy` is Hub-only** (`rulematch.IsHubOnly`): it may need to download and APPEND the whole
  message. Phase A had it device-capable.
- **Every IMAP rule mail is appended to Sent** and removed again for redirects: needed to detect an
  interrupted send (see above).
- Limits are a rolling 24 h, not calendar days.
- Bounces are moved to Trash (recoverable), not deleted.

## Known gaps / not verified

- **Only devmail (IMAP/SMTP) is exercised end to end.** The Gmail, JMAP and Graph importers and
  their Sent-copy cleanup compile but were not run against real servers. Graph's MIME create makes
  the message a draft-like item with the import time as received time (Graph allows no other way
  without EWS); flags are set by a PATCH afterwards.
- **The crash window between the provider accepting a message and the Hub recording it** is closed
  only once the Sent copy has synced (IMAP append, or the provider's own copy). If the Sent folder is
  not synced within the 2-minute grace, or the IMAP APPEND itself failed, the mail is sent again with
  the same Message-ID (receivers usually drop the duplicate). It is never lost.
- **A hanging send delays other work on that mailbox's second connection** (it is serialized, as for
  compose): a further rule job whose body is not stored yet waits up to `sendTimeout` (3 min) for
  its download. Separate send connections would remove this.
- The in-doubt check and the redirect Sent cleanup look only at synced mail; in watch mode the Sent
  folder may not be synced.
- A restored message is not new mail again because mail-core remembers removed Message-IDs for 7
  days and the restore keeps the original received date. A message that arrived "just now" and is
  restored more than 7 days later is not a real case, so this was not tested beyond the 7 days.
- `pruneCustody` handles at most 1000 expired copies per hourly run.
- Alerts are not delivered anywhere yet (`RaiseAlert` is a no-op) and there is no de-duplication of
  repeated alerts beyond "first pause for a reason".
- Not in scope and not built: auto-reply, webhooks, notify-to-channels, alert channels, the import
  command, any UI.
