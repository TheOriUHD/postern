# Review of rule mail (commit 3964cca)

Status: all fourteen findings fixed on branch `launch` (on top of 1349372). One line per finding below; tests are in `hub/internal/mail/review_b_test.go` unless noted. Migration `3200_rules_review_b.sql`.

| # | Status |
|---|---|
| 1 | Fixed. `mail_custody.finished_at` is set when the job reaches done; expiry counts from it. A copy is kept while any row needs it: unfinished, bounced and waiting for the user, or inside the 14-day bounce watch. Done rows that wait for the user are no longer pruned after 30 days. Test: `TestReviewBRetentionKeepsBouncedCopy`. `TestRuleMailCustodyRetention` was changed on purpose: the redirect copy now outlives the bounce window. |
| 2 | Fixed. An in-doubt send waits `inDoubtGrace` (10 min), then the provider's Sent folder is asked live through the new `provider.SentFinder` (IMAP, Gmail, Graph, JMAP), so watch mode does not matter. Outcomes: a sent copy means done; no copy means send again with the same Message-ID; an undecidable copy, or no answer within 6 h, holds the row for the user ("We could not confirm whether this was sent"). For IMAP the copy is put into Sent unseen before SMTP and marked seen after. Test: `TestReviewBInDoubtWaitsForSentFolder`. `TestRuleMailCrashBetweenStages` and `TestRuleAutoReplyRestart` now advance 11 min instead of 3 (intended). |
| 3 | Fixed. Only errors known to happen before hand-over count as not sent: `provider.NotSent`, dial/DNS, auth, permanent, rate limit, 4xx. Timeouts and lost connections after DATA (`provider.MaybeSent`) keep `send_started_at` and go through #2. Test: `TestReviewBSendTimeoutIsInDoubt`. |
| 4 | Fixed. Cleanup asks the provider for copies in the Sent folder only (`FindSent`). A copy that is also in another folder (Gmail) only loses the SENT label. Loop guards compare `normAddress`: lower case, without +tag, Gmail without dots. They cover identities and the mailbox address of the message's mailbox (at enqueue) and of the rule's scope (at save; all mailboxes for an unscoped rule). Test: `TestReviewBCleanupKeepsDeliveredCopy`. |
| 5 | Fixed. The queue lists every kind while it needs the user. Retry and Cancel (restore) work for all kinds; recipients only for redirect and forward. Siblings in needs_attention no longer hold a removal. Auth failures requeue by themselves once the mailbox is live and has synced, with backoff. Tests: `TestReviewBEveryKindHasAWayOut`, `TestReviewBAuthFailureRequeues`. |
| 6 | Fixed. The row is closed (conditional on its state) before the import. The import takes a lease (`restoring_at`); `restored_at` is set only after success; the worker resumes expired leases with a Message-ID dedupe. Test: `TestReviewBRestoreCrashSafe`. |
| 7 | Fixed. Redirect, forward and the reply refuse: our X-Postern-Id, three or more foreign Postern hops, `Auto-Submitted` other than `no`, mailer-daemon/postmaster senders, `multipart/report`, `Return-Path: <>`. The check runs at enqueue on stored headers (X-Postern-Id is now stored by every adapter, so no row is claimed) and again on the full header block. Redirect and forward carry the foreign ids on. Test: `TestReviewBLoopGuards`. |
| 8 | Fixed. `dueRows` includes stage-`sent` rows that wait for the user, so the cleanup runs. `finishSent` decides the status in SQL (`bounce_at`), and the cleanup reschedule no longer writes the status. Test: `TestReviewBBounceBeforeCleanup`. |
| 9 | Fixed. Undo falls back to the custody copy when the job row is gone. Test: `TestReviewBUndoAfterRowPruned`. |
| 10 | Fixed. Graph import of messages over 4 MB creates the message without attachments, adds them (upload session for large ones), and deletes the half-made message if that fails. Tests: `TestImportLargeMessage`, `TestImportLargeMessageCleansUp` (`hub/internal/providers/microsoft/largeimport_test.go`). |
| 11 | Fixed. The engine's activity commit adopts a failed or skipped outcome of the job with the same run_key, in the same transaction (webhook jobs already retry their note, PHASE-C). Test: `TestReviewBActivityAdoptsEarlyOutcome`. |
| 12 | Fixed. `claimFresh` re-reads the row after the claim and drops it if it is done or no longer due. Test: `TestReviewBCancelBeforeClaim`. |
| 13 | Fixed. Partial indexes `rule_outbound_open` and `rule_outbound_lane` (`WHERE stage != 'done'`); `dueRows` orders by `next_attempt_at, id`. Test: `TestDueRowsUseIndex` (`hub/internal/mail/automation/duequery_test.go`). |
| 14 | Fixed. Pruning runs per user with retention and in-use filters in SQL, in batches of 500. Test: `TestReviewBPruneNotStarved`. |

PHASE-C known gap (a webhook delivered twice after a crash, same `deliveryId`): unchanged by design.

I reviewed commit 3964cca; nothing in the repo was touched and I did not run tests. I traced each finding below through the surrounding code. Line numbers are as of 3964cca.

## Important

**1. Retention deletes a copy that a bounced redirect still needs, so the message is lost.**
- **Where:** `custody.go:173-178` (`custodyInUse` only counts `stage != 'done'`), `custody.go:507-539` (expiry counted from `created_at`), `rulemail_api.go:170-192` (resend after a bounce), `bounce.go:201`.
- **Scenario:** A redirect sits in needs_attention for 31 days (mailbox signed out). The user signs in and clicks Retry. It sends and goes sent → done. The next hourly prune deletes the `redirect_source` copy right away, because `created_at` + 30 days has passed. The recipient address is dead, so a bounce arrives a few minutes later. The source was already deleted for good, the copy is gone, and Retry fails permanently ("kept copy no longer exists"). Download .eml returns 409. The same happens with a retention of 1–5 days and a delayed DSN.
- **Fix:** Count a copy as in use while its row has `sent_at` within `bounceWatchDays`, or when `bounce_at` is set. Count expiry from when the row finished, not from `created_at`.

**2. A send interrupted by a crash is resent after any downtime longer than 2 minutes, before the Sent folder has synced.**
- **Where:** `rulemail.go:904-914`; `rulemail.go:472-492` keeps `next_attempt_at` unchanged.
- **Scenario:** The power fails during a send and the Hub is back an hour later. The row is due immediately. `MessageSent` is false because the Sent copy has not synced yet, and `started+2min` is long past, so the mail goes out a second time. On IMAP a crash between SMTP accept and APPEND can never be detected at all.
- **Fix:** At reconcile, set in-doubt rows to `now + grace`, and require a completed Sent-folder sync after restart (or a sync watermark newer than `send_started_at`) before resending. Otherwise hold the row for the user.

**3. A send that times out or hits a transport error is treated as a definite failure, which causes duplicates.**
- **Where:** `rulemail.go:957-979`, `classifyErr` at `rulemail.go:772-785`.
- **Scenario:** A large Gmail or Graph send hits the 3-minute `sctx` timeout after the provider already accepted it. `send_started_at` is cleared, the error is classed temporary, and the mail is resent a minute later without the in-doubt check.
- **Fix:** For deadline and transport errors after the request was written, keep `send_started_at` and go through the in-doubt path. Only clear it on definite refusals (4xx or permanent errors).

**4. The Sent-copy cleanup permanently deletes the delivered copy when the target delivers back into the same mailbox.**
- **Where:** `rulemail.go:1013-1044`; `mail/rulemail.go:150-157` searches the whole mailbox by `mark_key` and uses `OpDelete`, which is a permanent delete. The loop guard only compares against the primary address (`rulemail.go:348-354`, `rulemail_api.go:218-224`).
- **Scenario:** A rule redirects to an alias, a `+tag` address, or a group that includes the user. The source is already deleted for good. The received copy has the same Message-ID, so `MessagesByHeader` returns it and the cleanup deletes it. On Gmail the returned Sent ref is the same message as the Inbox copy (SENT+INBOX labels), so `Apply(OpDelete, sr.Ref)` destroys it directly. After 30 days only the expired custody copy existed, so the message is gone.
- **Fix:** Limit the cleanup to messages that are only in the Sent role folder (for Gmail, remove the SENT label rather than delete when INBOX is present). Extend the loop guard to identities, aliases and plus-addressing.

**5. Capture, delete and copy rows in needs_attention have no way out, and siblings wait on them forever.**
- **Where:**
  - `rulemail_api.go:56` lists only redirect and forward.
  - `rulemail_api.go:123` (`queueRow`) refuses other kinds, so there is no Retry for them.
  - A copy job cannot be cancelled (`rulemail_api.go:295`).
  - Nothing resets needs_attention after the mailbox signs in again (no other code touches that status).
  - `stageRemove` at `rulemail.go:873-878` waits on any sibling in `pending`, including one in needs_attention, and reschedules every 2 s without counting attempts.
- **Scenarios:**
  - One rule copies to a folder that was later deleted (permanent error, so needs_attention) and then captures. The capture never removes the message and keeps writing a reschedule forever. The alert points to an outbound id the UI cannot show.
  - A provider outage longer than about 8.5 h, or an auth error, leaves every capture or delete from that window stuck permanently, with the message still in the inbox.
- **Fix:** Add a retry/cancel API and list items for all kinds. Requeue auth-class rows automatically when the mailbox becomes healthy. In `stageRemove`, ignore siblings in needs_attention, or fail them after a bound.

**6. A restore can be marked done when nothing was imported.**
- **Where:** `custody.go:196-214`, and `restoreOutbound` at `rulemail_api.go:319-324`.
- **Scenarios:**
  - `restored_at` is set before `ImportMessage`. If the process is killed during the import (it can take up to 3 minutes), the copy stays marked restored. Later Restore calls return success without importing, and the user may then delete the copy.
  - `restoreOutbound` imports first and closes the row second. If `closeRestored` fails, a redirect the user "undid" is still sent by the worker.
- **Fix:** Use a lease (a `restoring_at` with a timeout) or a durable import job instead of a permanent claim. Close or cancel the row (conditional on stage) before importing.

**7. Mail loops are not prevented beyond this Hub's own ID.**
- **Where:** `rulemail_build.go:97-104`, `rulemail.go:342-355` and `rulemail.go:823-827`.
- **Problem:**
  - Redirect strips any foreign `X-Postern-Id` and `Auto-Submitted`.
  - Sending kinds never refuse mail with `Auto-Submitted` other than `no`, `multipart/report`, or a MAILER-DAEMON sender.
- **Scenarios:**
  - Two Postern Hubs redirecting to each other ping-pong.
  - A "redirect all" rule redirects the bounce of its own redirect to the dead address, which bounces again.
  - These loops are bounded only by the limits (100 per rule per day, breaker at 20 per minute).
- **Dead check:** The enqueue-time guard can never fire because `X-Postern-Id` is not in `storedHeaders` (`rulematch.go:428`). So the step still returns `Gone: true`. Later rules and legacy moves are dropped and the notification is suppressed (`engine.go:529-531`, `engine.go:600-602`), even though the worker later skips the job.
- **Fix:** Refuse sending kinds for auto-submitted mail and DSNs. Keep or count foreign Postern IDs (a hop count). Store `X-Postern-Id`.

## Minor

**8.** A bounce sets needs_attention on a row still in stage `sent` (`bounce.go:200-203`). From then on `dueRows` (`rulemail.go:495`) skips it, so the cleanup never runs and the row never reaches done. The row is never pruned and its custody copy is kept forever. A concurrent cleanup reschedule (`rulemail.go:1040`, which takes no claim) can also overwrite the status back to `sent`.

**9.** Activity undo uses only `OutboundID` (`activity.go:188-200`). After a done row is pruned (30 days), undo of a capture fails with "can't be undone any more" even though the capture copy still exists. It never falls back to `u.CustodyID`.

**10.** Microsoft Import rejects anything over 4 MiB base64 (`microsoft/import.go:31-33`). Captured, deleted or redirected messages larger than about 3 MB from Outlook mailboxes can never be restored, only downloaded. For the delete and redirect kinds the copy also expires.

**11.** The `rule_outbound` row is committed and the worker kicked (`rulemail.go:383-394`) before the activity row is inserted (`engine.go:652-667`). If the job finishes as skipped or failed first, `noteActivity` (`rulemail.go:795-808`) updates nothing, and the log later shows "done" with an undo.

**12.** Race between cancel and the worker:
- `dispatchRuleMail` reads rows and only then claims them (`rulemail.go:543-548`).
- A cancel via `restoreOutbound` in that gap leaves the worker holding a stale row in `pending`.
- `stageCustody` then re-creates the dropped custody copy before its transition fails. The result is an orphan "capture" kept forever.

**13.** `dueRows` filters on `stage != 'done'` and `status != …` and orders by `created_at`, so it cannot use `rule_outbound_due` (`rulemail.go:494-500`). It does a full scan on every kick (one per transition), and the send-lane query by `mailbox_id` has no usable index (`rulemail.go:589`). A partial index `WHERE stage != 'done'` would fix it.

**14.** `pruneCustody` takes the 1000 oldest copies across all users and filters in Go (`custody.go:507-508`). If those are all still retained (in use, or a user with longer retention), younger expired copies are never pruned.

## Checked and clean

- **Authorization:** Every new endpoint scopes by `p.UserID`. There is no IDOR on custody, queue, activity or .eml.
- **Recipients and headers:** Recipient changes are validated with `net/mail`. Subject, prefix and names go through `mime.QEncoding`, which encodes CR/LF, so there is no header injection.
- **Removal order:** Removal is queued in the same transaction as the stage change. The row only reaches `custody_saved` after the copy is written, fsynced, read back and its hash checked, and the custody row committed. I found no path that removes mail without a verified copy.
- **Duplicate processing:** A flock in `lifecycle` prevents a second Hub process. In-process claims plus stage-conditional updates prevent a double claim.

## Ranked

1. Retention deletes the copy a bounced redirect needs: permanent loss (#1).
2. Delivered copy permanently deleted by the Sent cleanup when the target is the user's own alias, plus-address or group (#4).
3. Duplicate sends after downtime longer than 2 minutes (#2) and after send timeouts (#3).
4. Stuck capture, delete and copy rows with no retry or cancel, and siblings blocked forever (#5).
5. Restore marked done without importing; undo not durable (#6).
6. Loops through bounces and other redirectors; the enqueue loop guard never fires (#7).
7. Minor: #8–#14.
