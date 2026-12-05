# Rules phase A: handover

Phase A of [RULES-PLAN.md](../RULES-PLAN.md) covers the protocol for the whole feature, conditions and exceptions, the shared matcher, test mode, the activity log with undo, the extended "test against recent mail", and a StepRunner registry for the later phases. Phase A does not implement custody, the outbound queue, sending, webhooks or alerts. Their endpoints return `501 not_implemented`.

## Where things are

| What | File |
|---|---|
| Wire types (source of truth for clients) | `packages/protocol/src/index.ts`, Rules section |
| Go DTOs | `hub/internal/mail/mailapi/rules.go`, `Rule` in `mailapi/types.go` |
| Matcher, validation, step classification, summaries | `hub/internal/mail/rulematch/` (Hub and device engines share it) |
| Engine: evaluation, planning, StepRunner registry, commit | `hub/internal/mail/automation/engine.go` |
| Deferred body pass, retry, give-up, activity pruning | `automation/pending.go` |
| Activity list and undo, settings | `automation/activity.go` |
| `POST /rules/test` on recent mail | `automation/ruletest.go` |
| Stub endpoints | `automation/stubs.go` (grep `STUB(phase`) |
| Rule CRUD, apply-to-existing, rules cache | `automation/rules.go` |
| Core additions (`RuleMessages`, `RecentMessageIDs`) | `mailapi/mailapi.go`, `mail/coreimpl.go` |
| Migration | `hub/internal/store/migrations/2520_rules_conditions.sql` |

## Final types

The TS definitions in `packages/protocol` carry the full doc comments, including limits and phase notes. The Go types mirror them field for field. In summary:

```ts
type RuleCondition =
  | { kind: "address"; part: "from"|"to"|"cc"|"reply_to"|"any_recipient"; op: "contains"|"not_contains"|"equals"|"domain"|"regex"; value: string }
  | { kind: "text"; part: "subject"|"body"|"attachment_name"; op: "contains"|"not_contains"|"equals"|"starts_with"|"ends_with"|"regex"; value: string }
  | { kind: "header"; name: string; op: "exists"|"not_exists"|"contains"|"equals"|"regex"; value?: string }
  | { kind: "has_attachments"; value: boolean }
  | { kind: "size"; op: "gt"|"lt"; kb: number }
  | { kind: "received_time"; days: number[]; from: "HH:MM"; to: "HH:MM" }   // wraps over midnight when to < from
  | { kind: "is_reply"; value: boolean }
  | { kind: "is_automated"; value: boolean };

type RuleStep =
  | { type: "redirect"; to: string[]; subjectPrefix?: string }            // sending, terminal, Hub-only  (phase C)
  | { type: "forward"; to: string[]; comment?: string; asAttachment?: boolean; keepSentCopy?: boolean } // sending, Hub-only (C)
  | { type: "reply"; text: string; keepSentCopy?: boolean }               // sending, Hub-only (E)
  | { type: "capture" }                                                   // terminal, Hub-only (B)
  | { type: "copy"; folderId: ID }                                        // (B)
  | { type: "delete"; permanent?: boolean }                               // terminal; to Trash now, permanent = Hub-only (B)
  | { type: "markUnread" } | { type: "unflag" }                           // now
  | { type: "webhook"; url: string }                                      // Hub-only (E)
  | { type: "notifyMessage"; message?: string; alertChannels?: boolean }; // Hub-only (E)

interface Rule {
  id; name; enabled; query /* "" allowed when conditions exist */; mailboxIds;
  conditions: RuleCondition[]; exceptions: RuleCondition[]; match: "all"|"any";
  mode: "live"|"test"; actions: RuleActions /* legacy */; steps: RuleStep[];
  stopProcessing; sortOrder; matchCount; lastMatchedAt?; createdAt; updatedAt?;
}
```

Go specifics:
- `RuleCondition` has custom JSON. `value` is a bool for `has_attachments`, `is_reply` and `is_automated`, and a string otherwise (Go fields `Flag` and `Value`).
- `RuleStep.SubjectPrefix` and `KeepSentCopy` are pointers so that "unset" can be told apart from `""` or `false`.
- `Rule.Normalize()` fills the defaults.
- `Rule.Fingerprint` (`json:"-"`) keys the compiled-matcher cache.

Other DTOs:
- `RuleTestRequest/Result/Message/Action`
- `RuleActivity`, `RuleActivityPage`
- `RuleUndo {commands?, custodyId?, outboundId?}`
- `RuleLimits`, `RuleSettings`
- `RuleCustody*`, `RuleOutbound*`, `Alert*`

`ErrorCode` gains `not_implemented`, which is `httpx.CodeNotImplemented` in Go.

### Validation rules (`rulematch.ValidateRule`)

- A rule may have at most 20 conditions and 20 exceptions. Values are 1 to 500 characters.
- Regex is RE2 and case-insensitive, and is compiled on save. Errors are 400 with a field path, for example `conditions.0.value: …`.
- A rule may have at most 10 steps and at most one terminal action. The legacy location actions (archive, trash, spam, move) count as one terminal.
- `markRead` with `markUnread`, and `flag` with `unflag`, are rejected as conflicts.
- A rule needs a name, a query or a condition, and at least one legacy action or step.
- New rules default to `mode: "live"`, or `"test"` when they contain a sending step. A PATCH that adds the first sending step without setting `mode` switches the rule to test.
- Existing rows migrate as live, with no conditions and no steps, so they behave exactly as before.

## StepRunner

Each step is executed by a runner registered under `rulematch.StepKey(step)`. The key is the step type, except that `delete` with `permanent: true` uses `"delete.permanent"`.

```go
type StepRunner interface {
	Run(ctx context.Context, sc *StepContext) StepResult
}
type StepRunnerFunc func(ctx context.Context, sc *StepContext) StepResult

type StepContext struct {
	UserID  string
	Rule    *mailapi.Rule
	Step    mailapi.RuleStep
	Index   int                  // position in Rule.Steps
	Message *mailapi.RuleMessage // row data + stored headers, no body
	Key     string               // "rules:<msg>:<rule>:step:<i>", stable: use it for idempotency
	Trigger string               // "newMail"
	Device  bool                 // device engine (Hub-only steps never reach a runner there)
	// sc.Content(ctx) loads the body (cached per message within the batch)
}

type StepResult struct {
	Outcome  string             // "" (= done) | done | skipped | failed
	Detail   string             // shown in the activity log
	Commands []mailapi.Command  // run in the batch's single Core.Exec; a failing command turns the entry "failed"
	Undo     *mailapi.RuleUndo  // nil = not reversible
	Gone     bool               // the message left its folder: later rules stop for it
}

func (s *Service) RegisterStep(key string, r StepRunner)
```

Example: the phase B capture step.

```go
s.RegisterStep(mailapi.StepCapture, StepRunnerFunc(func(ctx context.Context, sc *StepContext) StepResult {
	c, err := sc.Content(ctx)
	if err != nil {
		return StepResult{Outcome: mailapi.OutcomeFailed, Detail: err.Error()}
	}
	id, err := s.custody.Save(ctx, sc.UserID, "cus_"+hash(sc.Key), c) // idempotent on sc.Key
	if err != nil {
		return StepResult{Outcome: mailapi.OutcomeFailed, Detail: err.Error()}
	}
	return StepResult{
		Detail:   "Captured as " + id,
		Commands: []mailapi.Command{{ID: sc.Key, Type: "message.delete", MessageIDs: []string{sc.Message.Message.ID}}},
		Undo:     &mailapi.RuleUndo{CustodyID: id},
		Gone:     true,
	}
}))
```

Rules for runners:
- **Be fast.** Runners are called inside the new-mail path, before mail is announced. Anything slow or network-bound, such as sending or webhooks, must only persist a durable row, for example in an outbound queue, and return. A worker does the actual work.
- **Be idempotent on `sc.Key`.** Recovery of unsettled mail can re-run the same evaluation. Activity rows are deduplicated by `UNIQUE(user_id, run_key)`, and command IDs are derived from the key, but the runner's own side tables must deduplicate too.
- **Test mode never calls the runner.** The engine records the step as `simulated` with the step summary.
- **Unregistered steps** are recorded as `skipped` with the detail "Not available yet" in live mode, or `simulated` in test mode. Registering a runner is all a phase has to do for the step to go live.
- **Terminal steps** are ordered last by the planner. A live terminal step (or `Gone`) stops later rules for that message. A test-mode rule never stops processing.
- **Built-ins in phase A:** `markUnread`, `unflag` and `delete` (to Trash). See `registerBuiltinSteps`.
- **Undo hook.** `Service.RestoreCustody(ctx, userID, custodyID)` is the hook phase B sets so that undo can handle `RuleUndo.CustodyID`. While the hook is unset, such an undo returns 501. `OutboundID` undo is not wired yet (phase C).

## Tables (migration 2520)

`automation_rules` gains these columns:
- `conditions`, `exceptions`, `steps`: JSON, default `'[]'`
- `match_mode`: `'all'`
- `mode`: `'live'`

The names `match_mode` and `trigger_kind` avoid SQL keywords.

**`rule_activity`** stores one row per action of a matched rule:
- Columns: `id` ("rac_…", time-sortable), `user_id`, `run_key` (unique per user), `rule_id`, `rule_name`, `mode`, `trigger_kind`, `mailbox_id`, `message_id`, `thread_id`, `message_id_header`, `subject`, `from_email`, `action`, `summary`, `outcome` (done | simulated | skipped | failed), `detail`, `undo` (JSON RuleUndo or NULL), `undone_at`, `created_at`.
- Indexes: `(user_id,id)`, `(user_id,rule_id,id)`, `(user_id,mailbox_id,id)` and `created_at`.
- The table is pruned hourly per user to `activityRetentionDays`.

**`rule_pending`** holds new mail whose remaining rules need the body:
- Columns: `message_id` PK, `user_id`, `rule_ids` (JSON, in rule order), `attempts`, `next_attempt_at`, `last_error`, `created_at`.
- The row is written in the same transaction as the rest of the evaluation, so it survives restarts.

**`rule_settings`** stores `user_id` PK, `settings` (JSON RuleSettings) and `updated_at`. When there is no row, the defaults apply:
- Time zone: the Hub's.
- Limits: 100 per rule per day, 200 per mailbox per day, a breaker at 20 per minute with a 15-minute pause.
- Retention: custody 30 days, activity 90 days.

## Endpoints

**Implemented:**
- `GET /rules/activity`: filters `ruleId`, `mailboxId`, `messageId`, `outcome` (comma list), `cursor` and `limit` (default 50, max 200).
- `POST /rules/activity/{id}/undo`: idempotent. It claims the row through `undone_at` and releases it on failure. It returns 409 when the action is not reversible or the message is gone, and 502 when the provider refuses.
- `GET` and `PUT /rules/settings`.
- `POST /rules/test` now also returns `messages[]` and `scanned`:
  - Each of the last 50 messages gets matched / undecided and the actions with their outcome.
  - Bodies are loaded only for undecided messages, within a 15s budget.
  - `count` is the condition match count when the rule has conditions, and the query count otherwise, as before.
- `POST /rules/{id}/apply` respects conditions. It does **not** run steps, and in test mode it only counts (`simulated`).

**Stubs (501 `not_implemented`, in `automation/stubs.go`):**
- Phase B, custody: `GET /rules/captured`, `GET /rules/captured/{id}`, `GET /rules/captured/{id}/eml`, `POST /rules/captured/{id}/restore`, `DELETE /rules/captured/{id}`
- Phase C, outbound queue: `GET /rules/queue`, `GET /rules/queue/{id}/eml`, `POST /rules/queue/{id}/retry`, `POST /rules/queue/{id}/recipients`, `POST /rules/queue/{id}/restore`
- Phase D, alerts: `GET /alerts`, `POST /alerts/{id}/dismiss`, `GET` and `PUT /alerts/channels`, `POST /alerts/channels/test`

In client mode, the clientmode proxy forwards `/rules/{x}/{y}…` (except `/rules/{id}/apply`) and `/alerts` to the Hub. Rule writes from devices accept the new fields and fill the same defaults optimistically.

## How evaluation works now (for the next phases)

- **New mail (Hub).**
  - `OnNewMessages` loads `RuleMessages` in one batch (rows, stored headers, attachment flag).
  - It evaluates enabled rules from an in-memory per-user cache, which is invalidated on every rule write. Compiled matchers are cached by rule ID and fingerprint.
  - It then commits: one `Core.Exec` for all commands, then one transaction for the activity rows, pending rows and match counts.
  - Measured: 200 rules × 1 message ≈ 29 µs in the matcher and ≈ 12 µs per message through `OnNewMessages` (both benchmarks are in the tests).
- **Three-valued matching.** `Eval` returns True, False or Unknown. Unknown means a body, attachment-name or unstored-header condition decides the result. The Hub never waits for a body on new mail:
  - The undecided rules, and every later rule if an undecided rule could stop processing, go to `rule_pending`.
  - The background loop fetches the body, finishes with `final=true, late=true` and deletes the row in the same transaction. It runs at start, when kicked, and every 30s.
  - Retry backoff is 30s, 2m, 10m, 30m, 1h, 3h, 6h, 12h. After 10 attempts the rules are recorded as `failed` (action `match`) and the row is dropped.
  - Late `category` or `notify` actions cannot apply after announcement, so they are recorded as `skipped` with a detail.
- **The query runs after the conditions** (`MatchMessage`), so a cheap condition miss short-circuits the search.
- **Legacy actions** are still merged across rules (trash > spam > move > archive). Command IDs and order are unchanged, so existing behaviour and recovery replay are unchanged. Steps run in list order, with the terminal step last.
- **Devices** (client mode, Hub away for 2 minutes):
  - They use the same matcher. Bodies are fetched inline.
  - They use their local time zone.
  - They write no activity and no pending rows.
  - Hub-only steps are skipped explicitly. They are never handed to a runner (tested in `TestDeviceSkipsHubOnlySteps`), so nothing is sent twice when the Hub comes back.
- **Undo formats.** `RuleUndo.Commands` hold the inverse commands, recorded only when the state actually changed (for example, unflag records undo only if the message was flagged). They run with IDs `rules-undo:<activityId>:<i>`.

## Notes and open items for the next phases

- **Limits are stored but not enforced.** Phase C must enforce `RuleLimits` and the breaker in the outbound worker, not in the runner.
- **`RecentMessageIDs` has no supporting index.** It filters by user and excludes drafts, outgoing, Trash and Spam, then sorts by `received_at DESC`. For large mailboxes, add an index on `messages(user_id, received_at)` in a later migration if `/rules/test` gets slow.
- **Sending steps must use the custody → queue state machine** (`RuleOutboundStage`), keyed by `sc.Key`. Set `StepResult.Undo.OutboundID` so undo can restore from the queue, and wire it in `activity.go` where `OutboundID` is currently unhandled.
- **Phase B must set `Service.RestoreCustody`** and register `capture`, `copy` and `delete.permanent`.
- **Phase E needs `notifyMessage` and `webhook` runners.** `notifyMessage` on the Hub path arrives after announcement only for deferred (body) rules. Decide whether to send it anyway; it is a separate notification, unlike `notify`.
- **The web editor is unchanged.** It sends only legacy fields in PATCH, so the new fields survive edits (verified in a test). UI for conditions, steps, activity and settings is still to be built.
- **The core fake** (`packages/core/src/fake`) returns an empty activity list and settings, and 501 for captured and queue.
