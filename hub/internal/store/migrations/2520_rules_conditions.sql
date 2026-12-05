-- mail-compose (automation): MailManager rules, phase A (docs/dev/RULES-PLAN.md
-- §3.1-3.2, docs/dev/rules/PHASE-A.md). Existing rules keep working: no
-- conditions, match "all", mode "live", no steps.

ALTER TABLE automation_rules ADD COLUMN conditions TEXT NOT NULL DEFAULT '[]'; -- JSON RuleCondition[]
ALTER TABLE automation_rules ADD COLUMN exceptions TEXT NOT NULL DEFAULT '[]'; -- JSON RuleCondition[]
ALTER TABLE automation_rules ADD COLUMN match_mode TEXT NOT NULL DEFAULT 'all';     -- all | any
ALTER TABLE automation_rules ADD COLUMN mode TEXT NOT NULL DEFAULT 'live';     -- live | test
ALTER TABLE automation_rules ADD COLUMN steps TEXT NOT NULL DEFAULT '[]';      -- JSON RuleStep[]

-- What rules did (or, in test mode, would have done) to which message. One
-- row per action of a matched rule. run_key makes a re-run of the same
-- evaluation (recovery of unsettled mail) a no-op. undo is JSON RuleUndo
-- (NULL = not reversible); undone_at is set once it was undone.
CREATE TABLE rule_activity (
  id                TEXT PRIMARY KEY,
  user_id           TEXT NOT NULL,
  run_key           TEXT NOT NULL,
  rule_id           TEXT NOT NULL DEFAULT '',
  rule_name         TEXT NOT NULL DEFAULT '',
  mode              TEXT NOT NULL,              -- live | test
  trigger_kind      TEXT NOT NULL,              -- newMail
  mailbox_id        TEXT NOT NULL DEFAULT '',
  message_id        TEXT NOT NULL DEFAULT '',
  thread_id         TEXT NOT NULL DEFAULT '',
  message_id_header TEXT NOT NULL DEFAULT '',
  subject           TEXT NOT NULL DEFAULT '',
  from_email        TEXT NOT NULL DEFAULT '',
  action            TEXT NOT NULL,              -- legacy action name or step type
  summary           TEXT NOT NULL DEFAULT '',
  outcome           TEXT NOT NULL,              -- done | simulated | skipped | failed
  detail            TEXT NOT NULL DEFAULT '',
  undo              TEXT,
  undone_at         TEXT,
  created_at        TEXT NOT NULL,
  UNIQUE (user_id, run_key)
);
CREATE INDEX rule_activity_user ON rule_activity(user_id, id);
CREATE INDEX rule_activity_rule ON rule_activity(user_id, rule_id, id);
CREATE INDEX rule_activity_mailbox ON rule_activity(user_id, mailbox_id, id);
CREATE INDEX rule_activity_created ON rule_activity(created_at);

-- New mail whose remaining rules need the message body (body / attachment
-- name / a header the row does not keep). The new-mail path never waits for
-- a body: it stores the row here, in the transaction that records the rest
-- of the evaluation, and a background pass fetches the body and finishes.
-- Rows survive restarts and are retried with backoff (self-healing).
CREATE TABLE rule_pending (
  message_id      TEXT PRIMARY KEY,
  user_id         TEXT NOT NULL,
  rule_ids        TEXT NOT NULL,                -- JSON array, in rule order
  attempts        INTEGER NOT NULL DEFAULT 0,
  next_attempt_at TEXT NOT NULL,
  last_error      TEXT NOT NULL DEFAULT '',
  created_at      TEXT NOT NULL
);
CREATE INDEX rule_pending_due ON rule_pending(next_attempt_at);

-- Per-user rule settings (JSON RuleSettings: time zone, sending limits,
-- retention). Absent = defaults.
CREATE TABLE rule_settings (
  user_id    TEXT PRIMARY KEY,
  settings   TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
